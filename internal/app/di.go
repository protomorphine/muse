package app

import (
	"flag"

	"protomorphine/muse/internal/config"
	"protomorphine/muse/internal/mail"
	"protomorphine/muse/internal/storage"
	"protomorphine/muse/internal/storage/cache"
	"protomorphine/muse/internal/vfs"

	"github.com/emersion/go-imap/v2/imapclient"
)

type container struct {
	mailbox *vfs.Mailbox

	mailSvc *mail.EmailService

	lettersRepo      mail.LettersRepository
	lettersRepoCache mail.LettersRepository

	mailboxesRepo      mail.MailboxesRepository
	mailboxesRepoCache mail.MailboxesRepository

	client *imapclient.Client

	config *config.Config
}

func newContainer() *container {
	return &container{}
}

func (c *container) Config() (*config.Config, error) {
	if c.config == nil {
		path := flag.String("config", config.DefaultPath(), "path to configuration file")
		flag.Parse()

		cfg, err := config.Load(*path)
		if err != nil {
			return nil, err
		}

		c.config = cfg
	}
	return c.config, nil
}

func (c *container) IMAPClient() (*imapclient.Client, error) {
	if c.client == nil {
		cfg, err := c.Config()
		if err != nil {
			return nil, err
		}

		client, err := imapclient.DialTLS(cfg.IMAP.Addr, nil)
		if err != nil {
			return nil, err
		}

		if err := client.Login(cfg.IMAP.Login, cfg.IMAP.Pass).Wait(); err != nil {
			return nil, err
		}

		c.client = client
	}

	return c.client, nil
}

func (c *container) LettersRepo() (mail.LettersRepository, error) {
	if c.lettersRepo == nil {
		client, err := c.IMAPClient()
		if err != nil {
			return nil, err
		}

		c.lettersRepo = storage.NewLettersRepo(client)
	}

	return c.lettersRepo, nil
}

func (c *container) LettersRepoCache() (mail.LettersRepository, error) {
	if c.lettersRepoCache == nil {
		repo, err := c.LettersRepo()
		if err != nil {
			return nil, err
		}

		c.lettersRepoCache = cache.NewLettersCache(repo)
	}

	return c.lettersRepoCache, nil
}

func (c *container) MailboxesRepo() (mail.MailboxesRepository, error) {
	if c.mailboxesRepo == nil {
		client, err := c.IMAPClient()
		if err != nil {
			return nil, err
		}

		c.mailboxesRepo = storage.NewMailboxesRepo(client)
	}

	return c.mailboxesRepo, nil
}

func (c *container) MailboxesRepoCache() (mail.MailboxesRepository, error) {
	if c.mailboxesRepoCache == nil {
		repo, err := c.MailboxesRepo()
		if err != nil {
			return nil, err
		}

		c.mailboxesRepo = cache.NewMailboxesCache(repo)
	}

	return c.mailboxesRepo, nil
}

func (c *container) MailService() (*mail.EmailService, error) {
	if c.mailSvc == nil {
		lettersRepo, err := c.LettersRepoCache()
		if err != nil {
			return nil, err
		}

		mailboxesRepo, err := c.MailboxesRepoCache()
		if err != nil {
			return nil, err
		}

		c.mailSvc = mail.NewEmailService(lettersRepo, mailboxesRepo)
	}

	return c.mailSvc, nil
}

func (c *container) Mailbox() (*vfs.Mailbox, error) {
	if c.mailbox == nil {
		cfg, err := c.Config()
		if err != nil {
			return nil, err
		}

		svc, err := c.MailService()
		if err != nil {
			return nil, err
		}

		c.mailbox = vfs.NewMailbox(svc, &cfg.Pagination)
	}

	return c.mailbox, nil
}
