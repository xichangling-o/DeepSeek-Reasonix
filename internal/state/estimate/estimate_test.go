package estimate

import (
	"reasonix/internal/base/testenv"
	"math"
	"path/filepath"
	"testing"
)

func sample(model string, tokens int) Sample {
	return Sample{ModelRef: model, Tokens: tokens, Requests: 1, DurationMs: 1000,
		Costs: []Money{{Currency: "USD", Amount: 0.01 * float64(tokens) / 1000}}}
}

// D.9 TestColdStart: no samples is a low-confidence answer with the cost side
// marked incomplete — no invented numbers.
func TestColdStart(t *testing.T) {
	est := EstimateTask(Request{Workspace: "w", PromptChars: 1000}, nil)
	if est.Confidence != ConfidenceLow {
		t.Fatalf("cold start confidence = %q, want low", est.Confidence)
	}
	if !est.CostIncomplete {
		t.Fatal("cold start did not mark the cost side incomplete")
	}
	if est.Tokens.P50 != 0 || est.Tokens.P90 != 0 {
		t.Fatalf("cold start band = %+v, want zeros", est.Tokens)
	}
}

func TestEnoughSamplesGainConfidence(t *testing.T) {
	samples := []Sample{sample("m", 100), sample("m", 200), sample("m", 300)}
	est := EstimateTask(Request{Workspace: "w", ModelRef: "m"}, samples)
	if est.Confidence != ConfidenceHigh {
		t.Fatalf("confidence = %q, want high", est.Confidence)
	}
	if est.Tokens.P50 != 200 {
		t.Fatalf("P50 = %v, want 200", est.Tokens.P50)
	}
	if est.Basis[0] != "same workspace" || est.Basis[1] != "same model" {
		t.Fatalf("basis = %v, want workspace+model", est.Basis)
	}
}

// D.6: p = (n-1) * q, linear interpolation between the neighbouring points.
func TestQuantileInterpolates(t *testing.T) {
	vals := []float64{10, 20, 30, 40}
	if got := quantile(vals, 0.5); got != 25 {
		t.Fatalf("P50 = %v, want 25", got)
	}
	// P90 of four points sits at index 2.7: 30 * 0.3 + 40 * 0.7 = 37.
	if got := quantile(vals, 0.9); math.Abs(got-37) > 1e-9 {
		t.Fatalf("P90 = %v, want 37", got)
	}
}

// Fewer than three same-model samples falls back to the workspace pool.
func TestSameModelPreferenceFallsBack(t *testing.T) {
	samples := []Sample{sample("a", 100), sample("a", 150), sample("b", 900), sample("b", 950)}
	est := EstimateTask(Request{Workspace: "w", ModelRef: "a"}, samples)
	// The whole pool is four points; the interpolated P50 sits between the
	// middle pair (150 and 900), at 525.
	if est.Tokens.P50 != 525 {
		t.Fatalf("P50 = %v, want the workspace pool's 525", est.Tokens.P50)
	}
}

// Currencies stay separate; a sample with no price marks the cost incomplete
// but does not erase the priced currencies.
func TestCostBandsPerCurrency(t *testing.T) {
	samples := []Sample{
		{ModelRef: "m", Tokens: 100, Costs: []Money{{Currency: "USD", Amount: 1}, {Currency: "CNY", Amount: 7}}},
		{ModelRef: "m", Tokens: 200, Costs: []Money{{Currency: "USD", Amount: 3}, {Currency: "CNY", Amount: 9}}},
		{ModelRef: "m", Tokens: 300, Costs: nil},
	}
	est := EstimateTask(Request{Workspace: "w", ModelRef: "m"}, samples)
	if !est.CostIncomplete {
		t.Fatal("a priced sample set with one unpriced sample did not mark incomplete")
	}
	if len(est.Cost) != 2 {
		t.Fatalf("cost = %+v, want USD and CNY separately", est.Cost)
	}
	for _, m := range est.Cost {
		want := 2.0
		if m.Currency == "CNY" {
			want = 8.0
		}
		if m.Amount != want {
			t.Fatalf("%s P50 = %v, want %v", m.Currency, m.Amount, want)
		}
	}
}

func TestCalibrateRoundTripAndRollingWindow(t *testing.T) {
	path := filepath.Join(testenv.TempDir(t), "session.jsonl")
	for i := 0; i < maxRecords+5; i++ {
		rec := Record{
			Estimate: Estimate{Tokens: Band{P50: 100, P90: 200}},
			Actual:   Actual{Tokens: 120},
		}
		if err := Calibrate(path, rec); err != nil {
			t.Fatalf("Calibrate: %v", err)
		}
	}
	median, count, err := Deviation(path)
	if err != nil {
		t.Fatalf("Deviation: %v", err)
	}
	if count != maxRecords {
		t.Fatalf("kept %d records, want the rolling %d", count, maxRecords)
	}
	if math.Abs(median-0.2) > 1e-9 {
		t.Fatalf("median relative error = %v, want 0.2", median)
	}
}

func TestDeviationOnMissingFile(t *testing.T) {
	median, count, err := Deviation(filepath.Join(testenv.TempDir(t), "none.jsonl"))
	if err != nil || count != 0 || median != 0 {
		t.Fatalf("missing file = %v,%v,%v, want zeros without error", median, count, err)
	}
}
