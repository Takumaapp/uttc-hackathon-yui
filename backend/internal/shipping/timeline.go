package shipping

import "time"

// タイムラインの段（api-design.md 4.9 の shipping.timeline）。
const (
	StepShipped   = "shipped"    // 発送済み
	StepInTransit = "in_transit" // 集荷・輸送中
	StepNearby    = "nearby"     // 配達エリアに到着
	StepDelivery  = "delivery"   // お届け予定
)

// 段の状態。
const (
	StepDone     = "done"
	StepCurrent  = "current"
	StepUpcoming = "upcoming"
)

var stepLabels = []struct{ Key, Label string }{
	{StepShipped, "発送済み"},
	{StepInTransit, "集荷・輸送中"},
	{StepNearby, "配達エリアに到着"},
	{StepDelivery, "お届け予定"},
}

// Step は目安のタイムラインの 1 段。At は目安の時刻（発送前は nil）。
type Step struct {
	Key   string     `json:"key"`
	Label string     `json:"label"`
	State string     `json:"state"`
	At    *time.Time `json:"at"`
}

// Timeline は目安のタイムライン（実際の荷物の位置ではない）。
//   - 発送前（shippedAt が nil）：全部 upcoming
//   - 発送後は、発送時刻と到着の日数の真ん中から段の時刻を割り出し、いまの時刻で done / current を決める
//   - 実際の状態が優先：受け取り済み（received=true）なら全部 done。目安だけで「お届け済み」にはしない
func Timeline(shippedAt *time.Time, eta ETA, received bool, now time.Time) []Step {
	steps := make([]Step, len(stepLabels))
	for i, s := range stepLabels {
		steps[i] = Step{Key: s.Key, Label: s.Label, State: StepUpcoming}
	}
	if shippedAt == nil {
		return steps
	}
	total := time.Duration(float64(eta.MinDays+eta.MaxDays) / 2 * float64(24*time.Hour))
	at := func(frac float64) *time.Time {
		t := shippedAt.Add(time.Duration(float64(total) * frac))
		return &t
	}
	steps[0].At = shippedAt
	steps[1].At = at(0.15)
	steps[2].At = at(0.7)
	steps[3].At = at(1)

	if received {
		for i := range steps {
			steps[i].State = StepDone
		}
		return steps
	}
	steps[0].State = StepDone
	currentSet := false
	for i := 1; i < len(steps); i++ {
		// 「お届け予定」は目安だけでは done にしない
		if i < len(steps)-1 && !now.Before(*steps[i].At) {
			steps[i].State = StepDone
			continue
		}
		if !currentSet {
			steps[i].State = StepCurrent
			currentSet = true
		}
	}
	return steps
}
