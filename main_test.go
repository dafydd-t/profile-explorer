package main

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/spf13/pflag"
)

func TestParseArgs(t *testing.T) {
	o, err := parseArgs([]string{"-d", "pyro", "-s", "checkout", "-t", "inuse_space", "--since", "6h"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if o.datasource != "pyro" || o.expr != `{service_name="checkout"}` || o.profileType != "inuse_space" || o.since != "6h" {
		t.Errorf("got %+v", o)
	}

	for _, bad := range [][]string{
		{"--since", "90m"},
		{"-s", "a", "-e", "{}"},
		{"stray"},
	} {
		if _, err := parseArgs(bad, io.Discard); err == nil {
			t.Errorf("parseArgs(%v) should fail", bad)
		}
	}
}

func TestHelpListsEveryFlag(t *testing.T) {
	var out strings.Builder
	_, err := parseArgs([]string{"--help"}, &out)
	if !errors.Is(err, pflag.ErrHelp) {
		t.Fatalf("got %v", err)
	}
	for _, flag := range []string{"--datasource", "--service", "--expr", "--profile-type", "--since", "--no-tui", "--top", "--version"} {
		if !strings.Contains(out.String(), flag) {
			t.Errorf("help lacks %s", flag)
		}
	}
}
