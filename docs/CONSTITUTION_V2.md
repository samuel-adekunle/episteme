# Constitution of Epistemic Fallibilism (v2)

A normative, mathematically coherent protocol for updating empirical models under uncertainty, discounting strategic bias, handling unexplained anomalies, auditing value commitments, and separating belief updates from action costs.

## 1. Domain & Partition

The belief set is partitioned strictly into two disjoint layers:

$$\mathcal{B} = \mathcal{C} \sqcup \mathcal{M}, \qquad \mathcal{C} \cap \mathcal{M} = \emptyset$$

* **Commitments ($\mathcal{C}$):** Action-guiding principles typed explicitly as either `INSTRUMENTAL_RULE` or `TERMINAL_VALUE`.
* **Models ($\mathcal{M}$):** Empirical hypotheses represented as a discrete probability simplex over mutually exclusive states plus an explicit misspecification ("Wrong Framing") hypothesis:

$$\mathcal{H}(b) = \{H_1, \dots, H_K, H_{\text{other}}\}, \qquad p_t(H_i) \ge \epsilon, \qquad \sum_{i} p_t(H_i) = 1$$

For simple binary claims, the shorthand schema uses `{true, false, unknown}` where `unknown` plays the role of $H_{\text{other}}$ (default prior `0.05`).

Each hypothesis $H_i$ carries a predictive probability $q_i = P(Y = 1 \mid H_i)$ for pre-registered binary forecasts. Because $H_{\text{other}}$ carries a base-rate predictive probability (default `0.50`), marginal forecasts remain strictly properly scorable:

$$p_{\text{pred}}(t) = \sum_{i} p_t(H_i)\, q_i$$

## 2. Axioms

### A1: Normative Fallibilism & Non-Zero Support

Fallibilism is a chosen constitutional meta-policy justified by proper scoring, Dutch-book coherence, and bounded regret rather than an empirical theorem immune to finite-sample errors. Every hypothesis retains non-zero probability mass $p_t(H_i) \ge \epsilon$ (Cromwell projection preserving $\sum_i p_t(H_i) = 1$ with $\epsilon > 0$ and $|\mathcal{H}|\epsilon < 1$).

### A2: Pre-Registered Calibration & Dual-Gate Review

Every forecast logs an immutable `p_before` snapshot prior to resolving outcome $Y \in \{0, 1\}$. Over the rolling window $W$ (minimum `min_samples` resolved outcomes), compute:

* **Bias z-score:**
  $$z_{\text{bias}} = \frac{\sum_{t \in W} (Y_t - p_t)}{\sqrt{\sum_{t \in W} p_t(1 - p_t)}}$$
* **Excess Brier variance z-score:** Let $S_t = (p_t - Y_t)^2$, $\mu_t = p_t(1 - p_t)$, and $\text{Var}(S_t \mid p_t) = p_t(1 - p_t)(1 - 2p_t)^2$:
  $$z_{\text{brier}} = \frac{\sum_{t \in W} (S_t - \mu_t)}{\sqrt{\sum_{t \in W} \text{Var}(S_t \mid p_t)}}$$
* **Base-rate regret:** Let $\bar{y}_W = \frac{1}{|W|}\sum_{t \in W} Y_t$ be the rolling empirical base rate:
  $$R_W = \frac{1}{|W|}\sum_{t \in W} (p_t - Y_t)^2 - \frac{1}{|W|}\sum_{t \in W} (\bar{y}_W - Y_t)^2$$

A mandatory model review triggers when $|z_{\text{bias}}| > z_{\max}$, OR $z_{\text{brier}} > z_{\max}$, OR $R_W > \Delta_{\text{regret}}$.

Well-calibrated uncertain forecasts (such as $p_t = 0.5$ on fair Bernoulli trials) maintain $\mathbb{E}[z_{\text{bias}}] = 0$, $\mathbb{E}[z_{\text{brier}}] = 0$, and Bessel-corrected $R_W \approx 0$ (using $\frac{|W|}{|W|-1}$ on empirical base-rate Brier when $|W| > 1$), suppressing false alarms on pure aleatoric variance.

### A3: Likelihood-Based Adversarial Channel

Strategic sources are modeled generatively rather than by multiplying signal weight by $(1 - a)$. Given $K \ge 2$ named hypotheses (excluding $H_{\text{other}}$), a source with base accuracy $r \in (0.5, 1)$, spin rate $a \in [0, 1]$, and preferred named hypothesis $H_{\text{pref}}$:

* **Self-serving report** ($s = H_{\text{pref}}$):
  $$L(s \mid H_{\text{pref}}) = r + a(1 - r), \qquad L(s \mid H_{j \neq \text{pref}, \text{other}}) = a + (1 - a)\frac{1 - r}{K - 1}, \qquad L(s \mid H_{\text{other}}) = a + (1 - a)\frac{1}{K}$$
  As $a \to 1$, the likelihood ratio collapses toward $1$ (cheap talk carries negligible weight).
* **Costly report against interest** ($s \neq H_{\text{pref}}$, $s \neq H_{\text{other}}$): Clamping $a_{\text{eff}} = \min(a, 0.999)$:
  $$L(s \mid H_s) = (1 - a_{\text{eff}}) r, \qquad L(s \mid H_{j \neq s, \text{other}}) = (1 - a_{\text{eff}})\frac{1 - r}{K - 1}, \qquad L(s \mid H_{\text{other}}) = (1 - a_{\text{eff}})\frac{1}{K}$$
  The $(1 - a_{\text{eff}})$ factor cancels during normalization, preserving the full diagnostic likelihood ratio $\frac{r(K - 1)}{1 - r}$ for admissions made against an adversary's incentive.

### A4: Anomaly & Misspecification Channel

Unexplained observations without a causal failure mechanism are never dropped to zero. Instead, `NoisyAnomaly` assigns likelihoods parameterized by surprise $s \in [0, 1]$ and glitch floor $\gamma \in (0, 1)$:

$$L(\text{anomaly} \mid H_{i \neq \text{other}}) = \gamma + (1 - \gamma)(1 - s), \qquad L(\text{anomaly} \mid H_{\text{other}}) = \gamma + (1 - \gamma)\cdot 0.5$$

A single glitch causes only a bounded perturbation against strong evidence. Repeated unexplained anomalies steadily shift mass onto $H_{\text{other}}$, triggering a misspecification review whenever $p_t(H_{\text{other}}) > \tau_{\text{unknown}}$.

### A5: Strict Typed Commitments

Every commitment $c \in \mathcal{C}$ must pass strict schema validation:

* **`INSTRUMENTAL_RULE`:** Must declare at least one `EmpiricalDependency(belief_id, required_hypothesis_id, min_probability)` linking it to $\mathcal{M}$. Empty dependency lists are rejected.
* **`TERMINAL_VALUE`:** May omit empirical dependencies only if it declares a non-empty natural `counterexample_test` and a positive `review_cadence_days`. Unanchored values are rejected.

### A6: Automated & Periodic Anti-Smuggling Audit

The audit engine checks the full graph continuously:

1. Flags an open `tension(c, m)` whenever any `INSTRUMENTAL_RULE` dependency has $p_t(H_{\text{req}}) < p_{\min}$ without a subsequent resolution covering that breach.
2. Flags overdue `TERMINAL_VALUE` reviews past `review_cadence_days` since the last recorded audit.
3. Surfaces beliefs tripping A2 calibration review or A4 `unknown` mass thresholds.
4. Surfaces pending R2 action switch recommendations.

## 3. Conflict Resolution & Action Policy

### R1: Explicit Conflict Resolution

Open tensions between $c \in \mathcal{C}$ and $m \in \mathcal{M}$ are resolved by appending an immutable `TensionResolved` event choosing one of:

* `NARROW_COMMITMENT` (restrict scope of $c$)
* `REVISE_MODEL` (reformulate hypotheses or gather decisive evidence for $m$)
* `PAY_MORAL_COST` (keep $c$ knowingly despite empirical pressure)
* `SUSPEND_COMMITMENT` (pause $c$ pending investigation)

### R2: Decoupled Expected-Utility Action Policy

Switching cost $\kappa \ge 0$ never dampens belief updates. Beliefs stay unbiased via exact log-space Bayes updates:

$$\log p_{t+1}(H_i) = \log p_t(H_i) + \log L(s \mid H_i) - \operatorname{logSumExp}_j\big(\log p_t(H_j) + \log L(s \mid H_j)\big)$$

An optional `ActionPolicy` defines candidate actions $a$ with utility payoffs $U(a, H_i)$ and a current action $a_0$. Switching to $a^* = \arg\max_a \mathbb{E}[U(a)]$ is recommended if and only if:

$$\mathbb{E}[U(a^*)] - \mathbb{E}[U(a_0)] > \kappa, \qquad \mathbb{E}[U(a)] = \sum_i p_t(H_i)\, U(a, H_i)$$

This decouples epistemic honesty from operational inertia and handles asymmetric ruin payoffs directly.
