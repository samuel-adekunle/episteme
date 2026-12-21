package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRunHelpExitsCleanly(t *testing.T) {
	for _, flag := range []string{"--help", "-h"} {
		if err := run([]string{flag}); err != nil {
			t.Fatalf("run([%q]) returned unexpected error: %v", flag, err)
		}
	}
}

func TestNewCLICommands(t *testing.T) {
	dir := t.TempDir()
	beliefFile := filepath.Join(dir, "b.textproto")
	commFile := filepath.Join(dir, "c.textproto")
	if err := os.WriteFile(beliefFile, []byte(`
id: "b1"
title: "Test Belief"
falsification_criteria: "fails"
epsilon: 0.001
hypotheses { id: "true" label: "True" prior: 0.6 predictive_prob: 0.9 }
hypotheses { id: "false" label: "False" prior: 0.3 predictive_prob: 0.1 }
hypotheses { id: "unknown" label: "Unknown" prior: 0.1 predictive_prob: 0.5 is_unknown: true }
action_policy {
  current_action_id: "hold"
  switching_cost: 0.1
  actions { action_id: "hold" label: "Hold" utility_by_hypothesis { key: "true" value: 1.0 } utility_by_hypothesis { key: "false" value: 0.0 } utility_by_hypothesis { key: "unknown" value: 0.0 } }
  actions { action_id: "move" label: "Move" utility_by_hypothesis { key: "true" value: 0.0 } utility_by_hypothesis { key: "false" value: 1.0 } utility_by_hypothesis { key: "unknown" value: 0.5 } }
}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(commFile, []byte(`
id: "term1"
title: "Honesty"
statement: "Report calibrated beliefs."
kind: COMMITMENT_KIND_TERMINAL_VALUE
counterexample_test: "Find regime where distortion wins proper score."
review_cadence_days: 30
`), 0o600); err != nil {
		t.Fatal(err)
	}

	ledgerDir := filepath.Join(dir, "ledger")
	for _, args := range [][]string{
		{"--ledger", ledgerDir, "init"},
		{"--ledger", ledgerDir, "belief", "add", "--file", beliefFile},
		{"--ledger", ledgerDir, "commitment", "add", "--file", commFile},
		{"--ledger", ledgerDir, "signal", "add", "--belief", "b1", "--kind", "raw", "--likelihoods", "true=0.2,false=0.8,unknown=0.5"},
		{"--ledger", ledgerDir, "action", "switch", "--belief", "b1", "--to", "move", "--reason", "test switch"},
	} {
		if err := run(args); err != nil {
			t.Fatalf("run(%v) failed: %v", args, err)
		}
	}

	// Overdue audit makes --fail-on-dirty return an error.
	if err := run([]string{"--ledger", ledgerDir, "audit", "--fail-on-dirty"}); err == nil {
		t.Fatal("expected audit --fail-on-dirty to fail before terminal value audit")
	}

	// Recording a failed audit keeps it dirty.
	if err := run([]string{"--ledger", ledgerDir, "commitment", "audit", "--id", "term1", "--passed", "false", "--note", "needs work"}); err != nil {
		t.Fatalf("commitment audit false failed: %v", err)
	}
	if err := run([]string{"--ledger", ledgerDir, "audit", "--fail-on-dirty"}); err == nil {
		t.Fatal("expected audit --fail-on-dirty to fail after passed=false")
	}

	// Recording a passed audit makes it clean.
	if err := run([]string{"--ledger", ledgerDir, "commitment", "audit", "--id", "term1", "--passed", "true", "--note", "passed"}); err != nil {
		t.Fatalf("commitment audit true failed: %v", err)
	}
	if err := run([]string{"--ledger", ledgerDir, "audit", "--fail-on-dirty"}); err != nil {
		t.Fatalf("expected clean audit --fail-on-dirty, got %v", err)
	}
}
