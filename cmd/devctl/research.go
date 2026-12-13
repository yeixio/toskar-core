package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/yeixio/toskar-sdks/go/api"
)

// Research in the terminal (#1583): toskarctl research asks with the
// Research effort (#1358), so the question is split into parts, each looked
// up on the web, and the answer is a report with numbered sources. It's
// saved as a chat too, and with --out as a Markdown file.

const researchUsage = `usage: toskarctl research [--out file] [--model id] [--timeout d] <question>
  Researches a question on the web and prints a report with numbered
  sources. It's also saved as a chat in History; --out writes the report
  to a file as well.`

// researchIO is where research prints the report, and what's happening.
type researchIO struct {
	out    io.Writer
	status io.Writer
}

func researchCommand(args []string, streams researchIO, client askClient) error {
	fs := flag.NewFlagSet("research", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	out := fs.String("out", "", "")
	model := fs.String("model", "", "")
	timeout := fs.Duration("timeout", 30*time.Minute, "")
	positional, err := parseInterleaved(fs, args)
	if err != nil {
		return &exitError{code: 2, msg: err.Error() + "\n" + researchUsage}
	}
	question := strings.TrimSpace(strings.Join(positional, " "))
	if question == "" {
		return &exitError{code: 2, msg: researchUsage}
	}
	c, err := client(*timeout)
	if err != nil {
		return &exitError{code: 1, msg: err.Error()}
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	req := api.ChatJSONRequestBody{Message: question, Effort: ptrTo("research"), Client: ptrTo("terminal")}
	if *model != "" {
		req.ModelId = ptrTo(*model)
	}
	fmt.Fprintln(streams.status, "Researching: Toskar looks up each part of the question on the web. This can take a few minutes.")
	var report strings.Builder
	for e, err := range c.ChatStream(ctx, req) {
		if err != nil {
			return &exitError{code: 1, msg: err.Error()}
		}
		switch e.Type {
		case "token":
			report.WriteString(e.Content)
			fmt.Fprint(streams.out, e.Content)
		case "replace":
			// What was shown is replaced, such as a draft for the report.
			report.Reset()
			report.WriteString(e.Content)
		}
	}
	text := strings.TrimSpace(report.String()) + "\n"
	fmt.Fprintln(streams.out)
	if *out == "" {
		return nil
	}
	if err := os.WriteFile(*out, []byte(text), 0o600); err != nil {
		return &exitError{code: 1, msg: err.Error()}
	}
	fmt.Fprintf(streams.status, "Saved the report to %s.\n", *out)
	return nil
}
