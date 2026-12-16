package eval

import (
	"encoding/json"
	"fmt"
)

const DeltaSchema = "midden.eval-delta/v1"

// FeatureDelta records a deterministic before/after comparison for a feature
// evaluated against fixed synthetic fixtures.
type FeatureDelta struct {
	Feature        string  `json:"feature"`
	Metric         string  `json:"metric"`
	Baseline       float64 `json:"baseline"`
	Candidate      float64 `json:"candidate"`
	Delta          float64 `json:"delta"`
	ImprovementPct float64 `json:"improvement_pct"`
	Measurable     bool    `json:"measurable"`
	Notes          string  `json:"notes"`
}

// DeltaReport summarizes measurable offline eval deltas for release features.
type DeltaReport struct {
	Schema   string         `json:"schema"`
	Features []FeatureDelta `json:"features"`
	Valid    bool           `json:"valid"`
}

// CompareFeature builds a deterministic before/after comparison. When lowerIsBetter
// is true (e.g. token budget / prompt size), candidate < baseline is positive;
// otherwise (e.g. capture rate / citation coverage), candidate > baseline is positive.
func CompareFeature(feature, metric string, baseline, candidate float64, lowerIsBetter bool, notes string) FeatureDelta {
	var delta float64
	if lowerIsBetter {
		delta = baseline - candidate
	} else {
		delta = candidate - baseline
	}
	var pct float64
	if baseline > 0 {
		pct = (delta / baseline) * 100
	} else if delta > 0 {
		pct = 100
	}
	return FeatureDelta{
		Feature:        feature,
		Metric:         metric,
		Baseline:       baseline,
		Candidate:      candidate,
		Delta:          delta,
		ImprovementPct: pct,
		Measurable:     delta > 0,
		Notes:          notes,
	}
}

func BuildDeltaReport(features []FeatureDelta) (DeltaReport, error) {
	if len(features) == 0 {
		return DeltaReport{Schema: DeltaSchema, Features: []FeatureDelta{}}, fmt.Errorf("eval delta requires at least one feature")
	}
	allMeasurable := true
	for _, item := range features {
		if !item.Measurable {
			allMeasurable = false
		}
	}
	return DeltaReport{
		Schema:   DeltaSchema,
		Features: features,
		Valid:    allMeasurable,
	}, nil
}

func (r DeltaReport) JSON() ([]byte, error) {
	raw, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}
