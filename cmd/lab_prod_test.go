//go:build !dev

package cmd

import "testing"

func TestProdBuildExcludesLabCommand(t *testing.T) {
	for _, sub := range RootCmd.Commands() {
		if sub.Name() == "lab" {
			t.Fatalf("production build must not register 'lab' subcommand")
		}
		for _, alias := range sub.Aliases {
			if alias == "lab" {
				t.Fatalf("production build must not register 'lab' alias on %q", sub.Name())
			}
		}
	}

	found, _, err := RootCmd.Find([]string{"lab"})
	if err == nil && found != nil && found.Name() == "lab" {
		t.Fatalf("production build resolved 'lab' command unexpectedly")
	}
}
