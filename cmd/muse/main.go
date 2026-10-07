package main

import (
	"log/slog"
	"os"
	"time"

	"protomorphine/muse/internal/app"
	"protomorphine/muse/internal/log"

	"github.com/lmittmann/tint"
)

func main() {
	stderr := os.Stderr

	slog.SetDefault(slog.New(
		tint.NewTextHandler(stderr, &tint.Options{
			TimeFormat: time.Kitchen,
			AddSource:  true,
		}),
	))

	if err := app.NewApp().Run(); err != nil {
		slog.Error("error while running app", log.Err(err))
		os.Exit(1)
	}
}
