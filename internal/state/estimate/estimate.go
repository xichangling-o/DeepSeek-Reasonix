// Package estimate answers "what will this task cost" before it runs (WS4).
// The existing cost fields (stats/query.go) answer whether a *total* is
// trustworthy after the fact; this package turns the same telemetry into a
// P50/P90 band before the fact, and records the deviation afterwards so the
// band can be calibrated.
//
// Local only: samples come from the session's own telemetry side-cars, and the
// calibration records never leave the machine.
package estimate

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sort"
)

// Request describes the task about to run, in the features the estimator
// buckets on.
type Request struct {
	Workspace    string `json:"workspace"`
	SessionID    string `json:"sessionId,omitempty"`
	PromptChars  int    `json:"promptChars"`
	FilesTouched int    `json:"filesTouched,omitempty"`
	TemplateID   string `json:"templateId,omitempty"`
	ModelRef     string `json:"modelRef,omitempty"`
}

// Band is a two-point interval: what half the comparable tasks cost, and what
// the slow tail looks like.
type Band struct {
	P50 float64 `json:"p50"`
	P90 float64 `json:"p90"`
}

// Confidence grades how much the band is worth. Low means "sampled too
// little to trust" — the UI shows the label rather than a number that would
// be invented.
type Confidence string

const (
	ConfidenceLow    Confidence = "low"
	ConfidenceMedium Confidence = "medium"
	ConfidenceHigh   Confidence = "high"
)

// Estimate is the pre-task answer.
type Estimate struct {
	Tokens         Band    `json:"tokens"`
	Requests       Band    `json:"requests"`
	DurationMs     Band    `json:"durationMs"`
	Cost           []Money `json:"cost,omitempty"`
	Confidence     Confidence `json:"confidence"`
	CostIncomplete bool    `json:"costIncomplete,omitempty"`
	Basis          []string `json:"basis,omitempty"`
}

// Money is one currency's amount. Subscriptions are never folded into it —
// the API-priced estimate and the subscription's own estimateCost stay
// separate fields, as the usage port spells them.
type Money struct {
	Currency string  `json:"currency"`
	Amount   float64 `json:"amount"`
}

// Actual is what the task really spent, recorded when it ends.
type Actual struct {
	Tokens     int   `json:"tokens"`
	Requests   int   `json:"requests"`
	DurationMs int64 `json:"durationMs"`
}

// Record binds one estimate to its actual, for calibration.
type Record struct {
	Estimate Estimate `json:"estimate"`
	Actual   Actual   `json:"actual,omitempty"`
	At       int64    `json:"at"`
}

// Sample is one historical session's totals, what the estimator reads off the
// telemetry side-cars.
type Sample struct {
	PromptChars  int
	FilesTouched int
	Tokens       int
	Requests     int
	DurationMs   int64
	Costs        []Money
	ModelRef     string
}

// EstimateTask produces the band for a task from comparable samples. Fewer
// than three samples is a low-confidence answer, and a sample missing a price
// makes the whole cost side incomplete: the band never invents precision.
func EstimateTask(req Request, samples []Sample) Estimate {
	matched := bucketMatch(req, samples)
	tokens := bandOf(len(matched), func(i int) float64 { return float64(matched[i].Tokens) })
	requests := bandOf(len(matched), func(i int) float64 { return float64(matched[i].Requests) })
	duration := bandOf(len(matched), func(i int) float64 { return float64(matched[i].DurationMs) })
	cost, incomplete := costBand(matched)
	conf := confidence(len(matched), incomplete)
	var basis []string
	if len(matched) > 0 {
		basis = append(basis, "same workspace")
	}
	if req.ModelRef != "" {
		sameModel := 0
		for _, s := range matched {
			if s.ModelRef == req.ModelRef {
				sameModel++
			}
		}
		if sameModel >= minSamples && sameModel == len(matched) {
			basis = append(basis, "same model")
		}
	}
	return Estimate{
		Tokens: tokens, Requests: requests, DurationMs: duration,
		Cost: cost, Confidence: conf, CostIncomplete: incomplete, Basis: basis,
	}
}

// minSamples is what a band needs before it is allowed to look like a number.
const minSamples = 3

// bucketMatch keeps the samples comparable to the request. The caller already
// filtered samples to the request's workspace (samples come from that
// workspace's telemetry side-cars); what remains here is the same-model
// preference: when the same-model slice is itself big enough, it wins outright
// (D.6: 样本优先取同工作区同 modelRef).
func bucketMatch(req Request, samples []Sample) []Sample {
	if req.ModelRef == "" {
		return samples
	}
	var sameModel []Sample
	for _, s := range samples {
		if s.ModelRef == req.ModelRef {
			sameModel = append(sameModel, s)
		}
	}
	if len(sameModel) >= minSamples {
		return sameModel
	}
	return samples
}

// bandOf takes the P50/P90 by linear interpolation over the sorted values
// (D.6: p = (n-1) * q, 相邻两点加权). No samples is a zero band, not an error:
// the caller grades it low-confidence.
func bandOf(n int, at func(int) float64) Band {
	if n == 0 {
		return Band{}
	}
	vals := make([]float64, n)
	for i := range vals {
		vals[i] = at(i)
	}
	sort.Float64s(vals)
	return Band{P50: quantile(vals, 0.50), P90: quantile(vals, 0.90)}
}

func quantile(sorted []float64, q float64) float64 {
	if len(sorted) == 1 {
		return sorted[0]
	}
	pos := float64(len(sorted)-1) * q
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	if lo == hi {
		return sorted[lo]
	}
	frac := pos - float64(lo)
	return sorted[lo]*(1-frac) + sorted[hi]*frac
}

// costBand returns the per-currency P50s, and reports incomplete when any
// sample lacks a price (D.6: 任一样本缺价 → CostIncomplete).
func costBand(samples []Sample) ([]Money, bool) {
	if len(samples) == 0 {
		return nil, true
	}
	currencies := map[string][]float64{}
	incomplete := false
	for _, s := range samples {
		if len(s.Costs) == 0 {
			incomplete = true
			continue
		}
		for _, m := range s.Costs {
			currencies[m.Currency] = append(currencies[m.Currency], m.Amount)
		}
	}
	var out []Money
	for cur, amounts := range currencies {
		sort.Float64s(amounts)
		out = append(out, Money{Currency: cur, Amount: quantile(amounts, 0.50)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Currency < out[j].Currency })
	return out, incomplete
}

func confidence(n int, costIncomplete bool) Confidence {
	if n < minSamples {
		return ConfidenceLow
	}
	if costIncomplete {
		return ConfidenceMedium
	}
	return ConfidenceHigh
}

// EstimatePath is where a session's calibration records live: a side-car
// beside the session file, the same convention the telemetry and team board
// use.
func EstimatePath(sessionPath string) string {
	if sessionPath == "" {
		return ""
	}
	return sessionPath + ".estimate.json"
}

// estimateFile is the on-disk shape: a rolling window of records, newest last.
type estimateFile struct {
	Schema  int      `json:"schema"`
	Records []Record `json:"records"`
}

const estimateSchema = 1

// maxRecords is the rolling window (D.6: records 最多保留 200 条滚动).
const maxRecords = 200

// Calibrate records what the task actually cost beside what was predicted.
// A missing file starts the window; a full one drops its oldest record.
func Calibrate(sessionPath string, rec Record) error {
	path := EstimatePath(sessionPath)
	if path == "" {
		return nil
	}
	var file estimateFile
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &file)
	}
	if file.Schema != estimateSchema {
		file = estimateFile{Schema: estimateSchema}
	}
	file.Records = append(file.Records, rec)
	if len(file.Records) > maxRecords {
		file.Records = file.Records[len(file.Records)-maxRecords:]
	}
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".estimate-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// Deviation reads the recorded estimate/actual pairs and answers the median
// relative error against P50 — the number the calibration exists to produce.
// An empty window reads as no deviation, not as zero error.
func Deviation(sessionPath string) (medianRelError float64, count int, err error) {
	path := EstimatePath(sessionPath)
	if path == "" {
		return 0, 0, nil
	}
	data, readErr := os.ReadFile(path)
	if readErr != nil {
		if os.IsNotExist(readErr) {
			return 0, 0, nil
		}
		return 0, 0, readErr
	}
	var file estimateFile
	if err := json.Unmarshal(data, &file); err != nil {
		return 0, 0, err
	}
	var errs []float64
	for _, r := range file.Records {
		if r.Actual.Tokens <= 0 || r.Estimate.Tokens.P50 <= 0 {
			continue
		}
		rel := (float64(r.Actual.Tokens) - r.Estimate.Tokens.P50) / r.Estimate.Tokens.P50
		errs = append(errs, math.Abs(rel))
	}
	if len(errs) == 0 {
		return 0, 0, nil
	}
	sort.Float64s(errs)
	return quantile(errs, 0.50), len(errs), nil
}
