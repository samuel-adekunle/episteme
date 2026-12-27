# episteme

Go 1.26 + Protobuf + Bazel implementation of the **Constitution of Epistemic Fallibilism (v2)**: a Bayesian multi-hypothesis belief engine, hybrid `.textproto` + compacted ProtoJSONL CLI ledger, 5-scenario adversarial Monte Carlo simulator, and self-contained offline HTML dashboards.

See [docs/CONSTITUTION_V2.md](docs/CONSTITUTION_V2.md) for the mathematical specification and [proto/episteme/v2/episteme.proto](proto/episteme/v2/episteme.proto) for the canonical schema.

## Core Design

- **Multi-hypothesis simplex + `Unknown` bucket:** Unexplained anomalies shift mass onto `H_other` instead of dropping refuting signals to zero.
- **Exact generative adversarial channel (A3):** Self-serving claims from a biased source collapse toward likelihood ratio `1`, while costly admissions against interest preserve full diagnostic odds.
- **Properly calibrated Dual Gate (A2):** Scores immutable `p_before` forecasts using bias z-score, excess Brier variance z-score, and rolling Bessel-corrected base-rate regret. Suppresses false alarms on fair aleatoric variance.
- **Decoupled switching cost (R2):** Beliefs stay unbiased; switching cost `kappa` gates only expected-utility action recommendations.
- **Strict typed commitments (A5/A6):** `INSTRUMENTAL_RULE` requires `EmpiricalDependency` links into `M`; `TERMINAL_VALUE` requires a natural `counterexample_test` and review cadence.

## Build & Test

```bash
bazel test //...
bazel build //cmd/episteme
```

`bazel test //...` runs `buf_lint_test` (`buf.yaml`) alongside engine, ledger, simulator, and report unit tests.

## Quickstart

```bash
BIN=./bazel-bin/cmd/episteme/episteme_/episteme

# Run the 5-scenario Monte Carlo benchmark and generate the offline HTML report
$BIN sim --scenarios scenarios --html docs/sim-benchmark.html --csv /tmp/sim.csv

# Inspect the sample ledger, run strict CI-style checks, and generate the offline HTML dashboard
$BIN --ledger examples/sample_ledger audit --fail-on-dirty
$BIN --ledger examples/sample_ledger export --html docs/sample-ledger.html

# Additional CLI operations
$BIN --ledger /tmp/ledger signal add --belief b1 --kind raw --likelihoods "true=0.8,false=0.2,unknown=0.5"
$BIN --ledger /tmp/ledger commitment audit --id epistemic_honesty --passed true --note "Reviewed counterexample"
$BIN --ledger /tmp/ledger action switch --belief b1 --to migrate_backup --reason "R2 trigger crossed"
```

## Generated Offline Reports

- `docs/sim-benchmark.html`: Head-to-head trajectories, alarm/detection rates, Brier scores, and log-loss across 5 scenarios (`v2_constitution` vs `naive_bayes` vs `dogmatic`).
- `docs/sample-ledger.html`: Sample live belief dashboard showing simplex distributions, calibration metrics, decoupled R2 action policies, commitments, and open `C <-> M` tensions.
- Live hosted reports: [episteme.sites.samuel-adekunle.software](https://episteme.sites.samuel-adekunle.software/)
