// Package log provides helper methods for slog
package log

import "log/slog"

func Op(op string) slog.Attr {
	return slog.Attr{Key: "op", Value: slog.StringValue(op)}
}

func Err(err error) slog.Attr {
	return slog.Attr{Key: "err", Value: slog.AnyValue(err)}
}
