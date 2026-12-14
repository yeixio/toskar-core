package main

import (
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"text/tabwriter"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

// Bringing your history in the terminal (#1578): toskarctl import reads an
// export from ChatGPT, Claude, or Open WebUI into your chats, the same as
// Settings › History › Bring your chats.

const importUsage = `usage: toskarctl import <file> [--preview] [--project id|name] [--with-projects] [--output json]
  Brings your chats in from a ChatGPT, Claude, or Open WebUI export (the
  .zip or .json file you downloaded). --preview lists what's in it and
  saves nothing. --project puts the chats in one of your projects.
  --with-projects makes the export's projects yours too.`

func importCommand(args []string, c daemonClient, out io.Writer) error {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	preview := fs.Bool("preview", false, "")
	project := fs.String("project", "", "")
	withProjects := fs.Bool("with-projects", false, "")
	output := outputFlag(fs)
	positional, err := parseInterleaved(fs, args)
	if err != nil {
		return &exitError{code: 2, msg: err.Error() + "\n" + importUsage}
	}
	if len(positional) != 1 {
		return &exitError{code: 2, msg: importUsage}
	}
	if err := checkOutput(*output); err != nil {
		return err
	}
	f, err := os.Open(positional[0])
	if err != nil {
		return &exitError{code: 1, msg: "Can't open the export: " + err.Error()}
	}
	defer f.Close()
	q := url.Values{}
	if *preview {
		q.Set("preview", "true")
	} else if *project != "" {
		var list []contracts.Project
		if err := c.request(http.MethodGet, "/projects", nil, &list); err != nil {
			return &exitError{code: 1, msg: err.Error()}
		}
		p, err := findProject(list, *project)
		if err != nil {
			return &exitError{code: 1, msg: err.Error()}
		}
		q.Set("project_id", p.ID)
	}
	if *withProjects && !*preview {
		q.Set("projects", "true")
	}
	// An export with pictures can be gigabytes: no time limit on the upload.
	upload := c
	upload.client = &http.Client{Transport: c.client.Transport}
	path := "/imports/chats?" + q.Encode()
	if *preview {
		var got contracts.ChatImportPreview
		if err := upload.send(http.MethodPost, path, f, "application/octet-stream", &got); err != nil {
			return &exitError{code: 1, msg: err.Error()}
		}
		if *output == "json" {
			return writeJSON(out, got)
		}
		fmt.Fprintf(out, "%s export: %d chats, %d messages. Nothing was saved.\n", exportName(got.Source), len(got.Chats), got.Messages)
		tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "UPDATED\tMESSAGES\tTITLE")
		for _, chat := range got.Chats {
			fmt.Fprintf(tw, "%s\t%d\t%s\n", chat.UpdatedAt.Local().Format("2006-01-02"), chat.Messages, chat.Title)
		}
		if err := tw.Flush(); err != nil {
			return err
		}
		for _, p := range got.Projects {
			fmt.Fprintf(out, "Project %s: %d chats. --with-projects makes it yours.\n", p.Name, p.Chats)
		}
		return nil
	}
	var got contracts.ChatImportResult
	if err := upload.send(http.MethodPost, path, f, "application/octet-stream", &got); err != nil {
		return &exitError{code: 1, msg: err.Error()}
	}
	if *output == "json" {
		return writeJSON(out, got)
	}
	fmt.Fprintf(out, "Brought in %d chats (%d messages) from %s. They're in History, marked Imported.\n", got.Imported, got.Messages, exportName(got.Source))
	if got.Projects > 0 {
		fmt.Fprintf(out, "Made %d projects from the export.\n", got.Projects)
	}
	return nil
}

func exportName(source string) string {
	switch source {
	case "chatgpt":
		return "ChatGPT"
	case "claude":
		return "Claude"
	case "openwebui":
		return "Open WebUI"
	}
	return source
}
