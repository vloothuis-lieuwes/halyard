// Command example is a terminal client for the shared Halyard demo server,
// which serves the tasks vocabulary.
//
//	go run ./cmd/halyard-demo            # in go/
//	go run ./example [-server URL]       # in go/client/tui/
//
// The token, if the server needs one, is read from HALYARD_TOKEN.
package main

//go:generate halyard gen -go tasks/tasks_gen.go -package tasks ../../../cmd/halyard-demo/tasks.json

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"

	"github.com/vloothuis-lieuwes/halyard/go/client/tui"
)

func main() {
	server := flag.String("server", "http://127.0.0.1:7730/halyard", "Halyard server `URL`")
	insecure := flag.Bool("insecure", false, "allow plain http to a host that is not loopback")
	logFile := flag.String("log", "", "report unsupported types to `FILE`")
	flat := flag.Bool("flat", false, "separate the columns with a rule instead of boxes")
	baseline := flag.Bool("baseline", false, "draw the baseline only, to see how pages degrade")
	flag.Parse()

	r := tui.NewRenderers()
	if !*baseline {
		RegisterTasks(r)
	}
	if *logFile != "" {
		f, err := os.OpenFile(*logFile, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		defer f.Close()
		r.SetLogger(slog.New(slog.NewTextHandler(f, nil)))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	err := tui.Run(ctx, tui.Config{Server: *server, Token: os.Getenv("HALYARD_TOKEN"), Renderers: r, Insecure: *insecure, Flat: *flat})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
