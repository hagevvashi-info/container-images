package lock

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	coordinationv1 "k8s.io/api/coordination/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

// env は、偽の API（Lease と Workflow）と、Sleep で進む偽の時計。
type env struct {
	t       *testing.T
	now     time.Time
	sleeps  int
	onSleep func(n int)
	cs      *fake.Clientset
	r       *Runner
}

func newEnv(t *testing.T, l *coordinationv1.Lease) *env {
	t.Helper()
	e := &env{t: t, now: t0}
	e.cs = fake.NewClientset(l)
	wf := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "argoproj.io/v1alpha1",
		"kind":       "Workflow",
		"metadata":   map[string]any{"name": "wf", "namespace": "argo"},
		"spec":       map[string]any{},
	}}
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{WorkflowGVR: "WorkflowList"}, wf)
	e.r = &Runner{
		Leases:      e.cs.CoordinationV1().Leases("ns"),
		Name:        "l",
		Annotations: an,
		Dynamic:     dyn,
		Now:         func() time.Time { return e.now },
		Sleep: func(d time.Duration) {
			e.now = e.now.Add(d)
			e.sleeps++
			if e.onSleep != nil {
				e.onSleep(e.sleeps)
			}
		},
		Logf: func(format string, args ...any) { t.Logf(format, args...) },
	}
	return e
}

func (e *env) lease() *coordinationv1.Lease {
	e.t.Helper()
	l, err := e.cs.CoordinationV1().Leases("ns").Get(context.Background(), "l", metav1.GetOptions{})
	if err != nil {
		e.t.Fatal(err)
	}
	return l
}

func (e *env) setAnnotation(k, v string) {
	e.t.Helper()
	l := e.lease()
	if l.Annotations == nil {
		l.Annotations = map[string]string{}
	}
	l.Annotations[k] = v
	if _, err := e.cs.CoordinationV1().Leases("ns").Update(context.Background(), l, metav1.UpdateOptions{}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) shutdown() string {
	e.t.Helper()
	wf, err := e.r.Dynamic.Resource(WorkflowGVR).Namespace("argo").Get(context.Background(), "wf", metav1.GetOptions{})
	if err != nil {
		e.t.Fatal(err)
	}
	v, _, _ := unstructured.NestedString(wf.Object, "spec", "shutdown")
	return v
}

func heldBy(holder string, secs int32, beat string) *coordinationv1.Lease {
	l := lease(holder, t0, secs)
	if beat != "" {
		l.Annotations = map[string]string{an.HolderSeen: holder + " " + beat}
	}
	return l
}

var ctx = context.Background()

func TestAcquireFreeThenRelease(t *testing.T) {
	e := newEnv(t, lease("", t0, 0))
	code, err := e.r.Acquire(ctx, "me", time.Hour, time.Minute, 15*time.Second, 300*time.Second)
	if err != nil || code != 0 {
		t.Fatalf("取れない: %d %v", code, err)
	}
	if CurrentHolder(e.lease(), e.now) != "me" {
		t.Fatal("持ち主が me でない")
	}
	if err := e.r.Release(ctx, "me"); err != nil {
		t.Fatal(err)
	}
	if CurrentHolder(e.lease(), e.now) != "" {
		t.Fatal("手放した後も持ち主がいる")
	}
}

func TestAcquireGivesUpWhileOtherHolds(t *testing.T) {
	e := newEnv(t, heldBy("human", 900, ""))
	code, err := e.r.Acquire(ctx, "me", time.Hour, time.Minute, 15*time.Second, 300*time.Second)
	if err != nil || code != ExitWaitExceeded {
		t.Fatalf("待つ上限で 3 にならない: %d %v", code, err)
	}
	if CurrentHolder(e.lease(), e.now) != "human" {
		t.Fatal("持ち主が変わった")
	}
}

func TestAcquireAfterHolderExpires(t *testing.T) {
	e := newEnv(t, heldBy("human", 30, ""))
	code, err := e.r.Acquire(ctx, "me", time.Hour, 2*time.Minute, 15*time.Second, 300*time.Second)
	if err != nil || code != 0 {
		t.Fatalf("期限切れの後に取れない: %d %v", code, err)
	}
	if e.now.Sub(t0) < 30*time.Second {
		t.Errorf("期限の前に取った（%v）", e.now.Sub(t0))
	}
	if !e.lease().Spec.AcquireTime.Time.Equal(e.now) {
		t.Error("取り直したのに acquireTime が古いまま")
	}
}

func TestAcquireTakesOverHolderWhoseHeartbeatStopped(t *testing.T) {
	e := newEnv(t, heldBy("other", 3600, "x"))
	code, err := e.r.Acquire(ctx, "me", time.Hour, 10*time.Minute, 15*time.Second, 300*time.Second)
	if err != nil || code != 0 {
		t.Fatalf("止まった持ち主から取れない: %d %v", code, err)
	}
	if d := e.now.Sub(t0); d < 300*time.Second {
		t.Errorf("印が 300 秒変わらない前に取った（%v）", d)
	}
	if CurrentHolder(e.lease(), e.now) != "me" {
		t.Fatal("持ち主が me でない")
	}
}

func TestAcquireWaitsWhileHolderHeartbeatChanges(t *testing.T) {
	e := newEnv(t, heldBy("other", 3600, "0"))
	e.onSleep = func(n int) { e.setAnnotation(an.HolderSeen, fmt.Sprintf("other %d", n)) }
	code, err := e.r.Acquire(ctx, "me", time.Hour, 10*time.Minute, 15*time.Second, 300*time.Second)
	if err != nil || code != ExitWaitExceeded {
		t.Fatalf("動いている持ち主から取った: %d %v", code, err)
	}
}

func TestAcquireDoesNotTakeOverHolderWithoutHeartbeat(t *testing.T) {
	e := newEnv(t, heldBy("human", 3600, ""))
	code, err := e.r.Acquire(ctx, "me", time.Hour, 10*time.Minute, 15*time.Second, 300*time.Second)
	if err != nil || code != ExitWaitExceeded {
		t.Fatalf("印の無い持ち主から取った: %d %v", code, err)
	}
}

func TestAcquireRetriesOnConflict(t *testing.T) {
	e := newEnv(t, lease("", t0, 0))
	conflicts := 1
	e.cs.PrependReactor("update", "leases", func(k8stesting.Action) (bool, runtime.Object, error) {
		if conflicts > 0 {
			conflicts--
			return true, nil, apierrors.NewConflict(schema.GroupResource{Resource: "leases"}, "l", fmt.Errorf("ぶつかった"))
		}
		return false, nil, nil
	})
	code, err := e.r.Acquire(ctx, "me", time.Hour, time.Minute, 15*time.Second, 300*time.Second)
	if err != nil || code != 0 || conflicts != 0 {
		t.Fatalf("ぶつかった後に読み直して取れない: %d %v", code, err)
	}
}

func TestReleaseByOtherDoesNothing(t *testing.T) {
	e := newEnv(t, heldBy("human", 900, ""))
	if err := e.r.Release(ctx, "me"); err != nil {
		t.Fatal(err)
	}
	if CurrentHolder(e.lease(), e.now) != "human" {
		t.Fatal("ほかの持ち主の権利を手放した")
	}
}

func TestStayRemovesHeartbeatAndKeepsHolder(t *testing.T) {
	e := newEnv(t, heldBy("me", 3600, "x"))
	if err := e.r.Stay(ctx, "me"); err != nil {
		t.Fatal(err)
	}
	l := e.lease()
	if CurrentHolder(l, e.now) != "me" || an.HeartbeatOf(l, "me") != "" {
		t.Fatalf("持ち主か印が違う: %+v %v", l.Spec, l.Annotations)
	}
}

func TestWatchStopsWorkflowOnStopRequest(t *testing.T) {
	e := newEnv(t, heldBy("me", 3600, "x"))
	e.onSleep = func(n int) {
		if n == 2 {
			e.setAnnotation(an.Stop, "人が使う")
		}
	}
	if err := e.r.Watch(ctx, "me", "argo", "wf", 30*time.Second, 180*time.Second, 0); err != nil {
		t.Fatal(err)
	}
	if e.shutdown() != "Stop" {
		t.Fatal("Workflow が止まっていない")
	}
	if !strings.HasPrefix(e.lease().Annotations[an.HolderSeen], "me 2026-") {
		t.Errorf("見張りが生存の印を書いていない: %q", e.lease().Annotations[an.HolderSeen])
	}
}

func TestWatchReleasesAndStopsWhenAgentGoesQuiet(t *testing.T) {
	e := newEnv(t, heldBy("me", 9000, "x"))
	e.setAnnotation(an.AgentSeen, "0")
	e.onSleep = func(n int) {
		if n <= 3 {
			e.setAnnotation(an.AgentSeen, fmt.Sprint(n))
		}
	}
	if err := e.r.Watch(ctx, "me", "argo", "wf", 30*time.Second, 180*time.Second, 0); err != nil {
		t.Fatal(err)
	}
	if e.shutdown() != "Stop" {
		t.Fatal("Workflow が止まっていない")
	}
	if CurrentHolder(e.lease(), e.now) != "" {
		t.Fatal("権利を手放していない")
	}
	// 最後に変わったのは 3 回目の眠りの後（90 秒）。180 秒変わらないのを見るのはその後
	if d := e.now.Sub(t0); d < 270*time.Second {
		t.Errorf("早すぎる（%v）", d)
	}
}

func TestWatchDoesNotCountBeforeAgentWroteOnce(t *testing.T) {
	e := newEnv(t, heldBy("me", 9000, "x"))
	c, cancel := context.WithCancel(ctx)
	defer cancel()
	e.onSleep = func(n int) {
		if n == 20 { // 600 秒
			cancel()
		}
	}
	if err := e.r.Watch(c, "me", "argo", "wf", 30*time.Second, 180*time.Second, 0); err != context.Canceled {
		t.Fatalf("見張りが途中で終わった: %v", err)
	}
	if e.shutdown() != "" || CurrentHolder(e.lease(), e.now) != "me" {
		t.Fatal("見張られる側が一度も書いていないのに止めた")
	}
}

func TestWatchReleasesAndStopsWhenAgentNeverWrites(t *testing.T) {
	// 見張られる側が動いていない（生存の印が一度も変わらない）。agentFirst（600 秒）たったら手放して止める
	e := newEnv(t, heldBy("me", 9000, "x"))
	e.setAnnotation(an.AgentSeen, "前の値")
	if err := e.r.Watch(ctx, "me", "argo", "wf", 30*time.Second, 180*time.Second, 600*time.Second); err != nil {
		t.Fatal(err)
	}
	if e.shutdown() != "Stop" {
		t.Fatal("Workflow が止まっていない")
	}
	if CurrentHolder(e.lease(), e.now) != "" {
		t.Fatal("権利を手放していない")
	}
	if d := e.now.Sub(t0); d < 600*time.Second || d > 630*time.Second {
		t.Errorf("止めた時が違う（%v。600 秒の後の最初の読みのはず）", d)
	}
}

func TestWatchFirstLimitDoesNotFireAfterAgentWrote(t *testing.T) {
	// 一度変われば、agentFirst は数えない（変わり続ける間は止めない）
	e := newEnv(t, heldBy("me", 9000, "x"))
	c, cancel := context.WithCancel(ctx)
	defer cancel()
	e.onSleep = func(n int) {
		e.setAnnotation(an.AgentSeen, fmt.Sprint(n))
		if n == 40 { // 1200 秒
			cancel()
		}
	}
	if err := e.r.Watch(c, "me", "argo", "wf", 30*time.Second, 180*time.Second, 600*time.Second); err != context.Canceled {
		t.Fatalf("見張りが途中で終わった: %v", err)
	}
	if e.shutdown() != "" || CurrentHolder(e.lease(), e.now) != "me" {
		t.Fatal("見張られる側が書き続けているのに止めた")
	}
}

func TestWatchDoesNotWriteHeartbeatForOtherHolder(t *testing.T) {
	e := newEnv(t, heldBy("human", 900, ""))
	c, cancel := context.WithCancel(ctx)
	defer cancel()
	e.onSleep = func(n int) {
		if n == 3 {
			cancel()
		}
	}
	_ = e.r.Watch(c, "me", "argo", "wf", 30*time.Second, 180*time.Second, 0)
	if v := e.lease().Annotations[an.HolderSeen]; v != "" {
		t.Fatalf("ほかの持ち主の Lease に印を書いた: %q", v)
	}
}

func TestEnsure(t *testing.T) {
	t.Run("無ければ作る", func(t *testing.T) {
		cs := fake.NewClientset()
		created, err := Ensure(ctx, cs.CoordinationV1().Leases("ns"), "ns", "l")
		if err != nil || !created {
			t.Fatalf("%v %v", created, err)
		}
		l, err := cs.CoordinationV1().Leases("ns").Get(ctx, "l", metav1.GetOptions{})
		if err != nil || l.Spec.HolderIdentity != nil {
			t.Fatalf("持ち主なしで作られていない: %v %v", l, err)
		}
	})
	t.Run("あれば触らない", func(t *testing.T) {
		cs := fake.NewClientset(heldBy("human", 900, ""))
		created, err := Ensure(ctx, cs.CoordinationV1().Leases("ns"), "ns", "l")
		if err != nil || created {
			t.Fatalf("%v %v", created, err)
		}
		for _, a := range cs.Actions() {
			if a.GetVerb() != "get" {
				t.Errorf("読む以外をした: %s", a.GetVerb())
			}
		}
	})
	t.Run("読んだ後にほかが作った", func(t *testing.T) {
		cs := fake.NewClientset()
		cs.PrependReactor("create", "leases", func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, apierrors.NewAlreadyExists(schema.GroupResource{Resource: "leases"}, "l")
		})
		created, err := Ensure(ctx, cs.CoordinationV1().Leases("ns"), "ns", "l")
		if err != nil || created {
			t.Fatalf("%v %v", created, err)
		}
	})
	t.Run("権限が無ければ失敗", func(t *testing.T) {
		cs := fake.NewClientset()
		cs.PrependReactor("get", "leases", func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "leases"}, "l", fmt.Errorf("だめ"))
		})
		if _, err := Ensure(ctx, cs.CoordinationV1().Leases("ns"), "ns", "l"); err == nil {
			t.Fatal("失敗しない")
		}
	})
}
