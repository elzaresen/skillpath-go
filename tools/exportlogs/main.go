// Command exportlogs turns a Claude Code session log (.jsonl) into a cleaned
// copy that is safe to publish: it keeps only the conversation (prompts,
// replies, tool calls and results), drops internal telemetry, and redacts
// paths, emails, names, account IDs, API keys and image data.
//
//	go run ./tools/exportlogs -in SESSION.jsonl -out agent-logs \
//	    -terms private-terms.txt
//
// -terms names a file with extra words to redact, one per line (for example
// your name or hostname), matched case-insensitively as whole words. A line
// "block:WORD" instead drops any whole string containing WORD, which suits
// output such as a directory listing of private project names. Keep that file
// out of the repo.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// keptTypes are the record types that make up the conversation itself.
var keptTypes = map[string]bool{"user": true, "assistant": true, "system": true}

// keptFields are the only top-level fields copied from each record.
var keptFields = []string{"type", "subtype", "uuid", "parentUuid", "timestamp", "message", "content", "level"}

var (
	emailRe = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	uuidRe  = regexp.MustCompile(`\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
	keyRe   = regexp.MustCompile(`sk-ant-[A-Za-z0-9_\-]{20,}`)
	maskRe  = regexp.MustCompile(`key …\S{4}`)
	tmpRe   = regexp.MustCompile(`/(?:private/)?tmp/claude-\d+|/var/folders/[^/\s"]+/[^/\s"]+/T`)
	homeRe  = regexp.MustCompile(`/Users/[^/\s"\\]+`)
	// Claude Code mangles the home path into project directory names.
	mangledHomeRe = regexp.MustCompile(`-Users-[A-Za-z0-9]+-`)
	// Commit e-mail trailers are fine to keep; the generic email rule would hide them.
	keepEmails = map[string]bool{"noreply@anthropic.com": true}
)

// redactor replaces sensitive text with placeholders, consistently.
type redactor struct {
	terms  []*regexp.Regexp
	blocks []string
	ids    map[string]string
}

func newRedactor(lines []string) *redactor {
	r := &redactor{ids: map[string]string{}}
	var words []string
	for _, l := range lines {
		if b, ok := strings.CutPrefix(l, "block:"); ok {
			r.blocks = append(r.blocks, strings.ToLower(b))
			continue
		}
		words = append(words, l)
	}
	// Longest first, so "Jane Doe" is replaced before "Jane".
	sort.Slice(words, func(i, j int) bool { return len(words[i]) > len(words[j]) })
	for _, w := range words {
		r.terms = append(r.terms, regexp.MustCompile(`(?i)\b`+regexp.QuoteMeta(w)+`\b`))
	}
	return r
}

func (r *redactor) text(s string) string {
	for _, b := range r.blocks {
		if strings.Contains(strings.ToLower(s), b) {
			return "<omitted: contained private names>"
		}
	}
	s = keyRe.ReplaceAllString(s, "<redacted-api-key>")
	s = maskRe.ReplaceAllString(s, "key …****")
	s = tmpRe.ReplaceAllString(s, "<tmp>")
	s = homeRe.ReplaceAllString(s, "~")
	s = mangledHomeRe.ReplaceAllString(s, "-Users-<user>-")
	s = emailRe.ReplaceAllStringFunc(s, func(m string) string {
		if keepEmails[m] {
			return m
		}
		return "<email>"
	})
	s = uuidRe.ReplaceAllStringFunc(s, func(m string) string {
		if id, ok := r.ids[m]; ok {
			return id
		}
		id := fmt.Sprintf("id-%04d", len(r.ids)+1)
		r.ids[m] = id
		return id
	})
	for _, t := range r.terms {
		s = t.ReplaceAllString(s, "<redacted>")
	}
	return s
}

// walk redacts every string in a decoded JSON value and drops image data.
func (r *redactor) walk(v any) any {
	switch x := v.(type) {
	case string:
		return r.text(x)
	case []any:
		for i := range x {
			x[i] = r.walk(x[i])
		}
		return x
	case map[string]any:
		if x["type"] == "image" {
			return map[string]any{"type": "text", "text": "<image omitted>"}
		}
		for k, val := range x {
			x[k] = r.walk(val)
		}
		return x
	default:
		return v
	}
}

func main() {
	in := flag.String("in", "", "session .jsonl file to export")
	out := flag.String("out", "agent-logs", "output directory")
	termsFile := flag.String("terms", "", "file with extra terms to redact, one per line")
	flag.Parse()
	if *in == "" {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*in, *out, *termsFile); err != nil {
		log.Fatal(err)
	}
}

func run(in, outDir, termsFile string) error {
	var terms []string
	if termsFile != "" {
		data, err := os.ReadFile(termsFile)
		if err != nil {
			return err
		}
		for _, line := range strings.Split(string(data), "\n") {
			if t := strings.TrimSpace(line); t != "" && !strings.HasPrefix(t, "#") {
				terms = append(terms, t)
			}
		}
	}
	r := newRedactor(terms)

	src, err := os.Open(in)
	if err != nil {
		return err
	}
	defer src.Close()
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	jsonl, err := os.Create(filepath.Join(outDir, "session.jsonl"))
	if err != nil {
		return err
	}
	defer jsonl.Close()
	md, err := os.Create(filepath.Join(outDir, "transcript.md"))
	if err != nil {
		return err
	}
	defer md.Close()
	fmt.Fprintln(md, "# Claude Code session transcript\n\nExported with `tools/exportlogs`. Paths, emails, names, account IDs, keys and images are redacted; long tool output is shortened here (see `session.jsonl` for the full records).")

	sc := bufio.NewScanner(src)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	enc := json.NewEncoder(jsonl)
	var kept int
	for sc.Scan() {
		var rec map[string]any
		if err := json.Unmarshal(sc.Bytes(), &rec); err != nil {
			return fmt.Errorf("line %d: %w", kept+1, err)
		}
		if t, _ := rec["type"].(string); !keptTypes[t] {
			continue
		}
		clean := map[string]any{}
		for _, k := range keptFields {
			if v, ok := rec[k]; ok {
				clean[k] = r.walk(v)
			}
		}
		if err := enc.Encode(clean); err != nil {
			return err
		}
		writeMarkdown(md, clean)
		kept++
	}
	if err := sc.Err(); err != nil {
		return err
	}
	log.Printf("kept %d records, %d ids pseudonymised", kept, len(r.ids))
	return nil
}

func writeMarkdown(w io.Writer, rec map[string]any) {
	msg, _ := rec["message"].(map[string]any)
	if msg == nil {
		return
	}
	role, _ := msg["role"].(string)
	switch c := msg["content"].(type) {
	case string:
		if strings.TrimSpace(c) != "" {
			fmt.Fprintf(w, "\n## %s\n\n%s\n", heading(role), c)
		}
	case []any:
		for _, b := range c {
			block, _ := b.(map[string]any)
			switch block["type"] {
			case "text":
				if t, _ := block["text"].(string); strings.TrimSpace(t) != "" {
					fmt.Fprintf(w, "\n## %s\n\n%s\n", heading(role), t)
				}
			case "tool_use":
				input, _ := json.MarshalIndent(block["input"], "", "  ")
				fmt.Fprintf(w, "\n**Tool call: %v**\n\n```json\n%s\n```\n", block["name"], shorten(string(input), 3000))
			case "tool_result":
				fmt.Fprintf(w, "\n<details><summary>Tool result</summary>\n\n```\n%s\n```\n</details>\n", shorten(resultText(block["content"]), 1500))
			}
		}
	}
}

func heading(role string) string {
	if role == "assistant" {
		return "Claude"
	}
	return "User"
}

func resultText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []any:
		var parts []string
		for _, b := range x {
			if m, ok := b.(map[string]any); ok {
				if t, ok := m["text"].(string); ok {
					parts = append(parts, t)
				}
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

func shorten(s string, n int) string {
	s = strings.ReplaceAll(s, "```", "'''")
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n-- // don't cut a multi-byte character in half
	}
	return s[:n] + fmt.Sprintf("\n… (%d more characters)", len(s)-n)
}
