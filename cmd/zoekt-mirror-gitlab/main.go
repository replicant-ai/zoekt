// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//    http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Command zoekt-mirror-gitlab fetches all repos for a user from gitlab.
//
// It is recommended to use a gitlab personal access token:
// https://docs.gitlab.com/ce/user/profile/personal_access_tokens.html. This
// token should be stored in a file and the --token option should be used.
// In addition, the token should be present in the ~/.netrc of the user running
// Command mirror. For example, the ~/.netrc may look like:
//
//	machine gitlab.com
//	login oauth
//	password <personal access token>
package main

import (
	"flag"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	gitlab "gitlab.com/gitlab-org/api/client-go"

	"github.com/sourcegraph/zoekt/gitindex"
)

type ListProjectsFn func() ([]*gitlab.Project, error)

func main() {
	dest := flag.String("dest", "", "destination directory")
	gitlabURL := flag.String("url", "https://gitlab.com/api/v4/", "Gitlab URL. If not set https://gitlab.com/api/v4/ will be used")
	token := flag.String("token",
		filepath.Join(os.Getenv("HOME"), ".gitlab-token"),
		"file holding API token.")
	isMember := flag.Bool("membership", false, "only mirror repos this user is a member of ")
	isPublic := flag.Bool("public", false, "only mirror public repos")
	deleteRepos := flag.Bool("delete", false, "delete missing repos")
	excludeUserRepos := flag.Bool("exclude_user", false, "exclude user repos")
	namePattern := flag.String("name", "", "only clone repos whose name matches the given regexp.")
	excludePattern := flag.String("exclude", "", "don't mirror repos whose names match this regexp.")
	lastActivityAfter := flag.String("last_activity_after", "", "only mirror repos that have been active since this date (format: 2006-01-02).")
	groupId := flag.String("group_id", "", "only include repos nested (recursively) under this GitLab group ID")
	noArchived := flag.Bool("no_archived", false, "mirror only projects that are not archived")

	flag.Parse()

	if *dest == "" {
		log.Fatal("must set --dest")
	}

	var host string
	rootURL, err := url.Parse(*gitlabURL)
	if err != nil {
		log.Fatal(err)
	}
	host = rootURL.Host

	destDir := filepath.Join(*dest, host)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		log.Fatal(err)
	}

	content, err := os.ReadFile(*token)
	if err != nil {
		log.Fatal(err)
	}
	apiToken := strings.TrimSpace(string(content))

	client, err := gitlab.NewClient(apiToken, gitlab.WithBaseURL(*gitlabURL))
	if err != nil {
		log.Fatal(err)
	}

	var listProjects ListProjectsFn

	if *groupId != "" {
		// Group-specific project listing with recursive subgroup support
		opt := &gitlab.ListGroupProjectsOptions{
			ListOptions: gitlab.ListOptions{
				PerPage: 100,
			},
			IncludeSubGroups: gitlab.Ptr(true),
		}
		if *isPublic {
			opt.Visibility = gitlab.Ptr(gitlab.PublicVisibility)
		}
		if *noArchived {
			opt.Archived = gitlab.Ptr(false)
		}
		// Note: lastActivityAfter is not supported by ListGroupProjectsOptions
		// Note: membership and excludeUserRepos are ignored when using group_id

		if *lastActivityAfter != "" {
			log.Printf("Warning: --last_activity_after is not supported when using --group_id")
		}
		if *isMember {
			log.Printf("Warning: --membership is ignored when using --group_id")
		}
		if *excludeUserRepos {
			log.Printf("Warning: --exclude_user is ignored when using --group_id")
		}

		listProjects = func() ([]*gitlab.Project, error) {
			var allProjects []*gitlab.Project
			for {
				projects, resp, err := client.Groups.ListGroupProjects(*groupId, opt)
				if err != nil {
					return nil, err
				}

				// Filter out projects without default branch
				for _, project := range projects {
					if project.DefaultBranch == "" {
						continue
					}
					allProjects = append(allProjects, project)
				}

				if resp.NextPage == 0 {
					break
				}
				opt.Page = resp.NextPage
			}
			return allProjects, nil
		}
	} else {
		// Standard all-projects listing
		opt := &gitlab.ListProjectsOptions{
			ListOptions: gitlab.ListOptions{
				PerPage: 100,
			},
			Sort:       gitlab.Ptr("asc"),
			OrderBy:    gitlab.Ptr("id"),
			Membership: isMember,
		}
		if *isPublic {
			opt.Visibility = gitlab.Ptr(gitlab.PublicVisibility)
		}
		if *lastActivityAfter != "" {
			targetDate, err := time.Parse("2006-01-02", *lastActivityAfter)
			if err != nil {
				log.Fatal(err)
			}
			opt.LastActivityAfter = gitlab.Ptr(targetDate)
		}
		if *noArchived {
			opt.Archived = gitlab.Ptr(false)
		}

		listProjects = func() ([]*gitlab.Project, error) {
			var allProjects []*gitlab.Project
			for {
				projects, _, err := client.Projects.ListProjects(opt)
				if err != nil {
					return nil, err
				}

				for _, project := range projects {
					if project.DefaultBranch == "" {
						continue
					}
					if *excludeUserRepos && project.Namespace.Kind == "user" {
						continue
					}
					allProjects = append(allProjects, project)
				}

				if len(projects) == 0 {
					break
				}

				opt.IDAfter = &projects[len(projects)-1].ID
			}
			return allProjects, nil
		}
	}

	gitlabProjects, err := listProjects()
	if err != nil {
		log.Fatal(err)
	}

	log.Printf("Found %d projects to mirror", len(gitlabProjects))

	filter, err := gitindex.NewFilter(*namePattern, *excludePattern)
	if err != nil {
		log.Fatal(err)
	}

	{
		trimmed := gitlabProjects[:0]
		for _, p := range gitlabProjects {
			if filter.Include(p.NameWithNamespace) {
				trimmed = append(trimmed, p)
			}
		}
		gitlabProjects = trimmed
	}
	fetchProjects(destDir, apiToken, gitlabProjects)

	if *deleteRepos {
		if err := deleteStaleProjects(*dest, filter, gitlabProjects); err != nil {
			log.Fatalf("deleteStaleProjects: %v", err)
		}
	}
}

func deleteStaleProjects(destDir string, filter *gitindex.Filter, projects []*gitlab.Project) error {
	u, err := url.Parse(projects[0].HTTPURLToRepo)
	u.Path = ""
	if err != nil {
		return err
	}

	names := map[string]struct{}{}
	for _, p := range projects {
		u, err := url.Parse(p.HTTPURLToRepo)
		if err != nil {
			return err
		}

		names[filepath.Join(u.Host, u.Path)] = struct{}{}
	}

	if err := gitindex.DeleteRepos(destDir, u, names, filter); err != nil {
		log.Fatalf("deleteRepos: %v", err)
	}
	return nil
}

func fetchProjects(destDir, token string, projects []*gitlab.Project) {
	for _, p := range projects {
		u, err := url.Parse(p.HTTPURLToRepo)
		if err != nil {
			log.Printf("Unable to parse project URL: %v", err)
			continue
		}
		config := map[string]string{
			"zoekt.web-url-type": "gitlab",
			"zoekt.web-url":      p.WebURL,
			"zoekt.name":         filepath.Join(u.Hostname(), p.PathWithNamespace),

			"zoekt.gitlab-stars": strconv.Itoa(p.StarCount),
			"zoekt.gitlab-forks": strconv.Itoa(p.ForksCount),

			"zoekt.archived": marshalBool(p.Archived),
			"zoekt.fork":     marshalBool(p.ForkedFromProject != nil),
			"zoekt.public":   marshalBool(p.Visibility == gitlab.PublicVisibility),
		}

		cloneURL := p.HTTPURLToRepo
		dest, err := gitindex.CloneRepo(destDir, p.PathWithNamespace, cloneURL, config)
		if err != nil {
			log.Printf("cloneRepos: %v", err)
			continue
		}
		if dest != "" {
			fmt.Println(dest)
		}
	}
}

func marshalBool(b bool) string {
	if b {
		return "1"
	}
	return "0"
}
