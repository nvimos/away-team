// Command agentlog turns the JSON events of `opencode run --format json`
// (stdin) into a readable run log and ends it with the usage line away
// records (internal/usage):
//
//	opencode run --format json -m <model> "<prompt>" | go run ./tool/agentlog
package main

import (
	"bufio"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"away/internal/usage"
)

type event struct {
	Type string `json:"type"`
	Part struct {
		Text  string `json:"text"`
		Tool  string `json:"tool"`
		State struct {
			Status string `json:"status"`
			Title  string `json:"title"`
			Error  string `json:"error"`
			Output string `json:"output"`
			Input  struct {
				Command  string `json:"command"`
				FilePath string `json:"filePath"`
			} `json:"input"`
		} `json:"state"`
		Cost   float64 `json:"cost"`
		Tokens struct {
			Input     int64 `json:"input"`
			Output    int64 `json:"output"`
			Reasoning int64 `json:"reasoning"`
			Cache     struct {
				Read  int64 `json:"read"`
				Write int64 `json:"write"`
			} `json:"cache"`
		} `json:"tokens"`
	} `json:"part"`
}

func main() {
	if err := convert(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "agentlog:", err)
		os.Exit(1)
	}
}

// convert copies what it does not understand unchanged, so an error
// message or a changed event is never hidden.
func convert(in io.Reader, out io.Writer) error {
	var sum *usage.Usage
	r := bufio.NewReader(in)
	for {
		line, err := r.ReadString('\n')
		if line != "" {
			sum = usage.Add(sum, writeEvent(out, line))
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if sum != nil {
		fmt.Fprintln(out, sum)
	}
	return nil
}

func writeEvent(out io.Writer, line string) *usage.Usage {
	var e event
	line = strings.TrimRight(line, "\r\n")
	if json.Unmarshal([]byte(line), &e) != nil {
		fmt.Fprintln(out, line)
		return nil
	}
	p := e.Part
	switch e.Type {
	case "step_start":
	case "text":
		fmt.Fprintln(out, p.Text)
	case "tool_use":
		s := p.State
		fmt.Fprintf(out, "[%s] %s %s\n", p.Tool, s.Status, cmp.Or(s.Error, s.Input.Command, s.Input.FilePath, s.Title))
		// Indented, so a usage line in a file the agent reads is not counted.
		if o := strings.TrimSpace(s.Output); o != "" {
			fmt.Fprintln(out, "  "+strings.ReplaceAll(o, "\n", "\n  "))
		}
	case "step_finish":
		t := p.Tokens
		return &usage.Usage{In: t.Input + t.Cache.Read + t.Cache.Write, Out: t.Output + t.Reasoning, Cost: p.Cost}
	default:
		fmt.Fprintln(out, line)
	}
	return nil
}
