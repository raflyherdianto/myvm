package hub

import (
	"math"
	"strings"
	"testing"

	"myvm/internal/wire"
)

func TestABeatFromABadAgentIsCleaned(t *testing.T) {
	id := strings.Repeat("a", 64)
	zero := int64(0)
	b := cleanBeat(&wire.Beat{
		OS: "x\x00y" + strings.Repeat("z", 500), Cores: -1, CPUPct: math.NaN(), RAMUsedMB: -5,
		Networks: make([]wire.Network, 5000),
		Containers: []wire.Container{
			{ID: id, Name: "web", State: "running", CPUPct: 900, RAMMB: math.Inf(1), RAMLimitMB: &zero},
			{ID: id, Name: "web", State: "running"},
			{ID: "short", Name: "a", State: "running"},
			{ID: id, Name: "../../login", State: "running"},
			{ID: id, Name: "b", State: "on fire"},
			{ID: id, Name: "c", State: "running", ProtectedAs: "me"},
		},
	})
	if strings.Contains(b.OS, "\x00") || len(b.OS) > 100 || b.Cores != 0 || b.CPUPct != 0 || b.RAMUsedMB != 0 || len(b.Networks) != maxNetworks {
		t.Errorf("%+v", b)
	}
	if len(b.Containers) != 1 || b.Containers[0].CPUPct != 100 || b.Containers[0].RAMMB != 0 || b.Containers[0].RAMLimitMB != nil {
		t.Errorf("containers = %+v", b.Containers)
	}
}

func TestAStopFromABadAgentIsCleaned(t *testing.T) {
	id := strings.Repeat("a", 64)
	if cleanStop(&wire.Stop{ContainerID: id, Name: "web", Reason: "magic"}) || cleanStop(&wire.Stop{ContainerID: id, Name: "", Reason: "oom"}) {
		t.Error("an impossible stop was accepted")
	}
	s := wire.Stop{ContainerID: id, Name: "web", Reason: "oom", Logs: []wire.Line{{Level: "loud", Text: "a\x00\tb" + strings.Repeat("c", 9000)}}, RAM: []wire.Point{{T: 1}}}
	if !cleanStop(&s) || s.Logs[0].Level != "info" || !strings.HasPrefix(s.Logs[0].Text, "a\tb") || len(s.Logs[0].Text) > 5000 || len(s.RAM) != 0 {
		t.Errorf("%+v", s)
	}
}
