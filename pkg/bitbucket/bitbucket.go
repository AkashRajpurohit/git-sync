package bitbucket

import (
	"github.com/AkashRajpurohit/git-sync/pkg/config"
	"github.com/AkashRajpurohit/git-sync/pkg/helpers"
	"github.com/AkashRajpurohit/git-sync/pkg/logger"
	gitSync "github.com/AkashRajpurohit/git-sync/pkg/sync"
	"github.com/AkashRajpurohit/git-sync/pkg/token"
	bb "github.com/ktrysmt/go-bitbucket"
)

type BitbucketClient struct {
	tokenManager *token.Manager
	username     string
	email        string
}

func NewBitbucketClient(username, email string, tokens []string) *BitbucketClient {
	return &BitbucketClient{
		tokenManager: token.NewManager(tokens),
		username:     username,
		email:        email,
	}
}

func (c *BitbucketClient) GetTokenManager() *token.Manager {
	return c.tokenManager
}

func (c *BitbucketClient) createClient() (*bb.Client, error) {
	connect, login := bb.NewBasicAuth, c.username
	if c.email != "" {
		connect, login = bb.NewAPITokenAuth, c.email
	}

	client, err := connect(login, c.tokenManager.GetNextToken())
	if err != nil {
		return nil, err
	}
	client.HttpClient.Timeout = helpers.APITimeout

	return client, nil
}

func (c *BitbucketClient) Sync(cfg config.Config) error {
	repos, err := c.getRepos(cfg)
	if err != nil {
		return err
	}

	gitSync.LogRepoCount(len(repos), cfg.Platform)

	if cfg.IncludeWiki {
		logger.Info("Bitbucket removed wikis on 2026-08-20, so there are none to sync. Wikis backed up earlier are left as they are.")
	}

	gitSync.SyncWithConcurrency(cfg, repos, func(repo *bb.Repository) {
		gitSync.CloneOrUpdateRepo(cfg.Workspace, repo.Name, cfg)
	})

	return nil
}

func (c *BitbucketClient) getRepos(cfg config.Config) ([]*bb.Repository, error) {
	client, err := c.createClient()
	if err != nil {
		return nil, err
	}
	opt := &bb.RepositoriesOptions{
		Owner: cfg.Workspace,
		Page:  &[]int{1}[0],
	}

	var allRepos []*bb.Repository
	for {
		var repos *bb.RepositoriesRes
		err := gitSync.RetryWithTokens(cfg, len(c.tokenManager.GetAllTokens()), func() error {
			var listErr error
			repos, listErr = client.Repositories.ListForAccount(opt)
			if listErr == nil {
				return nil
			}

			logger.Debugf("Error with current token, trying next token: %v", listErr)
			if next, clientErr := c.createClient(); clientErr == nil {
				client = next
			}
			return listErr
		}, "list repositories")
		if err != nil {
			return nil, err
		}

		var reposToInclude []*bb.Repository

		for _, repo := range repos.Items {
			repoName := repo.Name

			if len(cfg.IncludeRepos) > 0 {
				if helpers.IsIncludedInList(cfg.IncludeRepos, repoName) {
					logger.Debug("[include_repos] Repo included: ", repoName)
					reposToInclude = append(reposToInclude, &repo)
				}

				continue
			}

			if len(cfg.ExcludeRepos) > 0 {
				if helpers.IsIncludedInList(cfg.ExcludeRepos, repoName) {
					logger.Debug("[exclude_repos] Repo excluded: ", repoName)
					continue
				}
			}

			if !cfg.IncludeForks && repo.Parent != nil {
				logger.Debug("[include_forks] Repo excluded: ", repoName)
				continue
			}

			logger.Debug("Repo included: ", repoName)
			reposToInclude = append(reposToInclude, &repo)
		}

		allRepos = append(allRepos, reposToInclude...)

		if len(repos.Items) == 0 || repos.Page*repos.Pagelen >= repos.Size {
			break
		}

		opt.Page = &[]int{*opt.Page + 1}[0]
	}

	return allRepos, nil
}
