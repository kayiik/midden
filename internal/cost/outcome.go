package cost

// OutcomeReport attributes recorded model usage and topology to one named
// deliverable or workflow. Missing cost is not converted to zero.
type OutcomeReport struct {
	Outcome          string         `json:"outcome"`
	Calls            int            `json:"calls"`
	Sessions         int            `json:"sessions"`
	InputTokens      int64          `json:"input_tokens"`
	OutputTokens     int64          `json:"output_tokens"`
	USD              *float64       `json:"usd,omitempty"`
	AIU              *float64       `json:"aiu,omitempty"`
	DurationMS       *int64         `json:"duration_ms,omitempty"`
	CallsWithoutCost int            `json:"calls_without_cost"`
	Topology         map[string]int `json:"topology"`
}

// Outcome summarizes observations already collected for one named result.
func Outcome(name string, observations []Observation) OutcomeReport {
	report := OutcomeReport{Outcome: name, Topology: map[string]int{}}
	sessions := map[string]bool{}
	for _, observation := range observations {
		event := observation.Event
		report.Calls++
		sessions[string(observation.Session.Tool)+":"+observation.Session.ID] = true
		report.Topology[string(observation.Session.Tool)+"/"+event.Model]++
		report.InputTokens += event.InputTokens
		report.OutputTokens += event.OutputTokens
		if event.USD != nil {
			if report.USD == nil {
				value := float64(0)
				report.USD = &value
			}
			*report.USD += *event.USD
		}
		if event.AIU != nil {
			if report.AIU == nil {
				value := float64(0)
				report.AIU = &value
			}
			*report.AIU += *event.AIU
		}
		if event.USD == nil && event.AIU == nil {
			report.CallsWithoutCost++
		}
		if event.DurationMS != nil {
			if report.DurationMS == nil {
				value := int64(0)
				report.DurationMS = &value
			}
			*report.DurationMS += *event.DurationMS
		}
	}
	report.Sessions = len(sessions)
	return report
}
