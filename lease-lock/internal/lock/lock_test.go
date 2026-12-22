package lock

import (
	"strings"
	"testing"
	"time"

	coordinationv1 "k8s.io/api/coordination/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

var (
	t0 = time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	an = NewAnnotations("example.com/")
)

func lease(holder string, renew time.Time, secs int32) *coordinationv1.Lease {
	l := &coordinationv1.Lease{ObjectMeta: metav1.ObjectMeta{Name: "l", Namespace: "ns"}}
	if holder != "" {
		h := holder
		mt := metav1.NewMicroTime(renew)
		l.Spec.HolderIdentity = &h
		l.Spec.RenewTime = &mt
		l.Spec.AcquireTime = &mt
		l.Spec.LeaseDurationSeconds = &secs
	}
	return l
}

func TestCurrentHolder(t *testing.T) {
	cases := []struct {
		name string
		l    *coordinationv1.Lease
		now  time.Time
		want string
	}{
		{"持ち主が空なら空", lease("", t0, 0), t0, ""},
		{"期限内なら持ち主", lease("a", t0, 60), t0.Add(59 * time.Second), "a"},
		{"期限を過ぎたら空", lease("a", t0, 60), t0.Add(61 * time.Second), ""},
		{"ちょうど期限なら空", lease("a", t0, 60), t0.Add(60 * time.Second), ""},
		{"期限の長さが無ければ空", func() *coordinationv1.Lease { l := lease("a", t0, 60); l.Spec.LeaseDurationSeconds = nil; return l }(), t0, ""},
		{"renewTime が無ければ acquireTime から数える", func() *coordinationv1.Lease { l := lease("a", t0, 60); l.Spec.RenewTime = nil; return l }(), t0.Add(30 * time.Second), "a"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := CurrentHolder(c.l, c.now); got != c.want {
				t.Errorf("CurrentHolder = %q, want %q", got, c.want)
			}
		})
	}
}

func TestTakenFromFreeSetsAcquireAndClearsStop(t *testing.T) {
	l := lease("", t0, 0)
	l.Annotations = map[string]string{an.Stop: "x"}
	n := an.Taken(l, "me", time.Hour, t0)
	if CurrentHolder(n, t0.Add(59*time.Minute)) != "me" {
		t.Fatalf("持ち主が me にならない: %+v", n.Spec)
	}
	if !n.Spec.AcquireTime.Time.Equal(t0) || *n.Spec.LeaseDurationSeconds != 3600 {
		t.Errorf("acquireTime か期限が違う: %+v", n.Spec)
	}
	if _, ok := n.Annotations[an.Stop]; ok {
		t.Error("止めてほしいの注記が残った")
	}
	if !strings.HasPrefix(n.Annotations[an.HolderSeen], "me ") {
		t.Errorf("生存の印が無い: %q", n.Annotations[an.HolderSeen])
	}
	if l.Annotations[an.Stop] != "x" {
		t.Error("元の Lease を書き換えた")
	}
}

func TestTakenBySameHolderKeepsAcquireTime(t *testing.T) {
	l := lease("me", t0, 600)
	n := an.Taken(l, "me", time.Hour, t0.Add(time.Minute))
	if !n.Spec.AcquireTime.Time.Equal(t0) {
		t.Errorf("同じ持ち主の更新で acquireTime が変わった: %v", n.Spec.AcquireTime)
	}
	if !n.Spec.RenewTime.Time.Equal(t0.Add(time.Minute)) {
		t.Errorf("renewTime が変わらない: %v", n.Spec.RenewTime)
	}
}

func TestReleasedClearsSpecAndMarks(t *testing.T) {
	l := lease("me", t0, 600)
	l.Annotations = map[string]string{an.Stop: "x", an.HolderSeen: "me 1", "other": "keep"}
	n := an.Released(l)
	if n.Spec.HolderIdentity != nil || n.Spec.RenewTime != nil {
		t.Errorf("spec が空にならない: %+v", n.Spec)
	}
	if len(n.Annotations) != 1 || n.Annotations["other"] != "keep" {
		t.Errorf("注記が違う: %v", n.Annotations)
	}
}

func TestStopRequestedOnlyForCurrentHolder(t *testing.T) {
	l := lease("me", t0, 600)
	l.Annotations = map[string]string{an.Stop: "人が使う"}
	if !an.StopRequested(l, "me", t0) {
		t.Error("持ち主なのに止めてほしいを見落とした")
	}
	if an.StopRequested(l, "other", t0) {
		t.Error("持ち主でないのに止めてほしいと読んだ")
	}
	if an.StopRequested(lease("me", t0, 600), "me", t0) {
		t.Error("注記が無いのに止めてほしいと読んだ")
	}
}

func TestHeartbeat(t *testing.T) {
	l := an.Taken(lease("", t0, 0), "me", time.Hour, t0)
	if an.HeartbeatOf(l, "me") == "" {
		t.Error("取った持ち主の印が読めない")
	}
	if an.HeartbeatOf(l, "m") != "" {
		t.Error("名前の前の一部が一致するだけの持ち主の印と読んだ")
	}
	if an.HeartbeatOf(l, "other") != "" {
		t.Error("ほかの持ち主の印と読んだ")
	}
	if an.HeartbeatOf(an.Unpinned(l), "me") != "" || an.HeartbeatOf(an.Released(l), "me") != "" {
		t.Error("手放した・印を消した後も印が残った")
	}
}

func TestUnchangedCountsFromLastChange(t *testing.T) {
	var u Unchanged
	if d := u.Observe("a", t0); d != 0 || u.Changes != 0 {
		t.Fatalf("初めて見た値: %v %d", d, u.Changes)
	}
	if d := u.Observe("a", t0.Add(10*time.Second)); d != 10*time.Second {
		t.Errorf("変わらない間の時間: %v", d)
	}
	if d := u.Observe("b", t0.Add(20*time.Second)); d != 0 || u.Changes != 1 {
		t.Errorf("変わった直後: %v %d", d, u.Changes)
	}
	if d := u.Observe("b", t0.Add(25*time.Second)); d != 5*time.Second {
		t.Errorf("変わってからの時間: %v", d)
	}
}
