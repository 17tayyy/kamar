package main

import (
	"regexp"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/17tayyy/kamar/internal/settings"
)

// ofBefore are the names the app of before gave its pages, and the one its agent had. The review of the inbox keeps its
// settings until it goes from the server.
var ofBefore = regexp.MustCompile(`(?i)bandeja|\binbox\b|(trust|confianza|factory|fábrica) ›|(settings|ajustes)( ›|,) (repositor)|strange (proposes|propone|asks|hears|te pide)|\bStrange('s|,| to| in)\b|\bde Strange\b`)

// The words of the terminal's help and of the settings name the pages there are.
func TestNoTextNamesAPageOfBefore(t *testing.T) {
	says := func(where string, texts ...string) {
		for _, s := range texts {
			if m := ofBefore.FindString(s); m != "" {
				t.Errorf("%s names %q: %s", where, m, s)
			}
		}
	}
	commands := 0
	var help func(c *cobra.Command)
	help = func(c *cobra.Command) {
		commands++
		says("kamar "+c.CommandPath(), c.Short, c.Long, c.Example)
		c.Flags().VisitAll(func(f *pflag.Flag) { says(c.CommandPath()+" --"+f.Name, f.Usage) })
		for _, sub := range c.Commands() {
			help(sub)
		}
	}
	help(newRootCmd())
	options := 0
	for _, o := range settings.Options {
		if o.Page == settings.PageInbox || o.Page == settings.PageChat {
			continue
		}
		options++
		says("the setting "+o.Key, o.En.Label, o.En.Desc, o.En.Says, o.En.Default, o.Es.Label, o.Es.Desc, o.Es.Says, o.Es.Default)
	}
	if commands < 30 || options < 30 {
		t.Fatalf("it read %d commands and %d settings", commands, options)
	}
}
