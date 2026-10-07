package app

import (
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"protomorphine/muse/internal/log"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
)

type App struct {
	container *container
}

func NewApp() *App {
	app := &App{container: newContainer()}
	return app
}

func (a *App) Run() error {
	done := make(chan os.Signal, 1)
	signal.Notify(done, syscall.SIGINT, syscall.SIGTERM)

	const op = "app.App.Run"
	slog.Info("started muse app", log.Op(op))

	cfg, err := a.container.Config()
	if err != nil {
		return err
	}

	opts := &fs.Options{MountOptions: fuse.MountOptions{Debug: false}}

	mailbox, err := a.container.Mailbox()
	if err != nil {
		return err
	}

	slog.Info("mounting filesystem", slog.String("mountpoint", cfg.Mountpoint))
	server, err := fs.Mount(cfg.Mountpoint, mailbox, opts)
	if err != nil {
		return err
	}

	<-done

	slog.Info("shutting down application")

	if err := server.Unmount(); err != nil {
		return err
	}

	return nil
}
