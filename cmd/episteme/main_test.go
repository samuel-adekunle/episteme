package main

import "testing"

func TestRunHelpExitsCleanly(t *testing.T) {
	for _, flag := range []string{"--help", "-h"} {
		if err := run([]string{flag}); err != nil {
			t.Fatalf("run([%q]) returned unexpected error: %v", flag, err)
		}
	}
}
