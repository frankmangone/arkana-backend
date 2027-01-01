package services

import (
	"bytes"
	"errors"
	"io"
	"strings"

	"gopkg.in/yaml.v3"
)

const frontmatterDelim = "---"

// frontmatter is every field a concept file may carry. A field not listed here
// is an error, so that a typo cannot silently drop a link.
type frontmatter struct {
	Title    string   `yaml:"title"`
	Summary  string   `yaml:"summary"`
	Area     string   `yaml:"area"`
	Aliases  []string `yaml:"aliases"`
	Requires []string `yaml:"requires"`
	KindOf   string   `yaml:"kindOf"`
	TaughtBy []string `yaml:"taughtBy"`
}

var errNoFrontmatter = errors.New("missing frontmatter")

// parseFile splits a concept file into its frontmatter and body.
func parseFile(raw string) (frontmatter, string, error) {
	var fm frontmatter

	text := strings.ReplaceAll(strings.TrimLeft(raw, "\uFEFF \t\r\n"), "\r\n", "\n")
	rest, found := strings.CutPrefix(text, frontmatterDelim+"\n")
	if !found {
		return fm, "", errNoFrontmatter
	}
	header, body, found := strings.Cut(rest, "\n"+frontmatterDelim)
	if !found {
		return fm, "", errNoFrontmatter
	}

	decoder := yaml.NewDecoder(bytes.NewReader([]byte(header)))
	decoder.KnownFields(true)
	if err := decoder.Decode(&fm); err != nil && !errors.Is(err, io.EOF) {
		return fm, "", errors.New("invalid frontmatter: " + err.Error())
	}

	return fm, strings.TrimLeft(body, "\n"), nil
}
