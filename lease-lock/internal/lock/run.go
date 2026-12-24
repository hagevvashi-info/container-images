package lock

import (
	"context"
	"errors"
	"fmt"
	"time"

	coordinationv1 "k8s.io/api/coordination/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
	coordinationv1client "k8s.io/client-go/kubernetes/typed/coordination/v1"
)

// ExitWaitExceeded は、ほかの持ち主がいるまま待つ上限を過ぎたときの終了コード。
const ExitWaitExceeded = 3

// WorkflowGVR は Argo Workflows の Workflow。
var WorkflowGVR = schema.GroupVersionResource{Group: "argoproj.io", Version: "v1alpha1", Resource: "workflows"}

// Runner は Lease 1 つの権利を取る・手放す・見張る。
type Runner struct {
	Leases      coordinationv1client.LeaseInterface // Lease の名前空間の Lease
	Name        string                              // Lease の名前
	Annotations Annotations
	Dynamic     dynamic.Interface // Workflow を止める（watch だけ）
	Now         func() time.Time  // 単調な時計を含む今の時刻（time.Now）
	Sleep       func(time.Duration)
	Logf        func(format string, args ...any)
}

func (r *Runner) get(ctx context.Context) (*coordinationv1.Lease, error) {
	return r.Leases.Get(ctx, r.Name, metav1.GetOptions{})
}

// put は resourceVersion を付けたまま書くので、読んだ後にほかの人が書いていれば Conflict（409）で失敗する。
func (r *Runner) put(ctx context.Context, l *coordinationv1.Lease) error {
	_, err := r.Leases.Update(ctx, l, metav1.UpdateOptions{})
	return err
}

// Acquire は、持ち主がいないか期限が切れていれば取る。持ち主の生存の印が holderStale 変わらなければ、その持ち主は止まったものとして取る。
// ほかの持ち主がいれば interval おきに読み直し、wait を過ぎたら ExitWaitExceeded を返す。
func (r *Runner) Acquire(ctx context.Context, holder string, hold, wait, interval, holderStale time.Duration) (int, error) {
	deadline := r.Now().Add(wait)
	var other Unchanged
	for {
		if err := ctx.Err(); err != nil {
			return 1, err
		}
		l, err := r.get(ctx)
		if err != nil {
			return 1, err
		}
		now := r.Now()
		who := CurrentHolder(l, now)
		if who != "" && who != holder {
			beat := r.Annotations.HeartbeatOf(l, who)
			quiet := other.Observe(who+"\x00"+beat, now)
			if beat != "" && quiet >= holderStale {
				r.Logf("%s の生存の印が %d 秒変わらない。%s は止まったものとして取る", who, int(quiet.Seconds()), who)
				who = ""
			}
		}
		if who == "" || who == holder {
			err := r.put(ctx, r.Annotations.Taken(l, holder, hold, now))
			if err == nil {
				r.Logf("Lease %s の権利を取った: 持ち主 %s、期限 %d 秒", r.Name, holder, int(hold.Seconds()))
				return 0, nil
			}
			if !apierrors.IsConflict(err) {
				return 1, err
			}
			r.Logf("ほかの人と同時に書いた（409）。読み直す")
			continue
		}
		if !now.Before(deadline) {
			r.Logf("%s が持っていたので取らなかった（%d 秒待った）", who, int(wait.Seconds()))
			return ExitWaitExceeded, nil
		}
		r.Logf("%s が持っている。待つ（上限 %d 秒）", who, int(wait.Seconds()))
		r.Sleep(interval)
	}
}

// Release は、holder が持ち主なら手放す（ほかの人が持っていれば何もしない）。
func (r *Runner) Release(ctx context.Context, holder string) error {
	for range 5 {
		l, err := r.get(ctx)
		if err != nil {
			return err
		}
		who := CurrentHolder(l, r.Now())
		if who != holder {
			if who == "" {
				who = "なし"
			}
			r.Logf("持ち主は %s で、%s ではないので何もしない", who, holder)
			return nil
		}
		err = r.put(ctx, r.Annotations.Released(l))
		if err == nil {
			r.Logf("Lease %s の権利を手放した: %s", r.Name, holder)
			return nil
		}
		if !apierrors.IsConflict(err) {
			return err
		}
	}
	return errors.New("手放せなかった（書き込みが 5 回続けてぶつかった）")
}

// Stay は、holder が持ち主なら持ち主の生存の印を消す（権利は期限まで持ったまま、印が無いので期限だけで切れる）。
func (r *Runner) Stay(ctx context.Context, holder string) error {
	for range 5 {
		l, err := r.get(ctx)
		if err != nil {
			return err
		}
		if CurrentHolder(l, r.Now()) != holder || r.Annotations.HeartbeatOf(l, holder) == "" {
			return nil
		}
		err = r.put(ctx, r.Annotations.Unpinned(l))
		if err == nil {
			r.Logf("%s の生存の印を消した。権利は期限まで持ったまま", holder)
			return nil
		}
		if !apierrors.IsConflict(err) {
			return err
		}
	}
	return errors.New("生存の印を消せなかった（書き込みが 5 回続けてぶつかった）")
}

// StopWorkflow は Argo Workflows の Workflow を止める（spec.shutdown を Stop にする）。
func (r *Runner) StopWorkflow(ctx context.Context, namespace, name string) error {
	_, err := r.Dynamic.Resource(WorkflowGVR).Namespace(namespace).Patch(ctx, name, types.MergePatchType,
		[]byte(`{"spec":{"shutdown":"Stop"}}`), metav1.PatchOptions{})
	return err
}

// Watch は、holder が持ち主の間、interval おきに読み、持ち主の生存の印を書く。
//   - 止めてほしいの注記が書かれたら、Workflow を止めて終わる。
//   - 見張られる側の生存の印が一度変わった後に agentStale 変わらなければ（見張られる側が途中で止まった）、
//     権利を手放してから Workflow を止めて終わる。
//   - agentFirst が 0 より大きく、見張られる側の生存の印が見張りを始めてから agentFirst の間一度も変わらなければ
//     （見張られる側が動いていない）、同じく権利を手放してから Workflow を止めて終わる。
//
// Lease を読めない間は、次の読みで確かめる。
func (r *Runner) Watch(ctx context.Context, holder, wfNamespace, workflow string, interval, agentStale, agentFirst time.Duration) error {
	var agent Unchanged
	started := r.Now()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		l, err := r.get(ctx)
		if err != nil {
			r.Logf("Lease を読めなかった（%v）。次の読みで確かめる", err)
			r.Sleep(interval)
			continue
		}
		now := r.Now()
		if r.Annotations.StopRequested(l, holder, now) {
			r.Logf("止めてほしいの注記が書かれた。Workflow %s を止める", workflow)
			return r.StopWorkflow(ctx, wfNamespace, workflow)
		}
		quiet := agent.Observe(l.Annotations[r.Annotations.AgentSeen], now)
		mine := CurrentHolder(l, now) == holder
		// 見張られる側は、起きた直後はまだ書いていない。一度変わったのを見てから数える
		if mine && agent.Changes > 0 && quiet >= agentStale {
			r.Logf("見張られる側の生存の印が %d 秒変わらない（途中で止まった）。権利を手放し、Workflow %s を止める", int(quiet.Seconds()), workflow)
			if err := r.Release(ctx, holder); err != nil {
				r.Logf("手放せなかった（%v）", err)
			}
			return r.StopWorkflow(ctx, wfNamespace, workflow)
		}
		if mine && agentFirst > 0 && agent.Changes == 0 && now.Sub(started) >= agentFirst {
			r.Logf("見張られる側の生存の印が、見張りを始めてから %d 秒一度も変わらない（動いていない）。権利を手放し、Workflow %s を止める", int(now.Sub(started).Seconds()), workflow)
			if err := r.Release(ctx, holder); err != nil {
				r.Logf("手放せなかった（%v）", err)
			}
			return r.StopWorkflow(ctx, wfNamespace, workflow)
		}
		if mine {
			if err := r.put(ctx, r.Annotations.Beaten(l, holder, now)); err != nil {
				if !apierrors.IsConflict(err) {
					r.Logf("生存の印を書けなかった（%v）。次の回に書く", err)
				} else {
					r.Logf("生存の印を書くときにほかの人と同時に書いた（409）。次の回に書く")
				}
			}
		}
		r.Sleep(interval)
	}
}

// Ensure は Lease が無ければ持ち主なしで作る。あれば何もしない。戻り値は作ったか。
func Ensure(ctx context.Context, leases coordinationv1client.LeaseInterface, namespace, name string) (bool, error) {
	_, err := leases.Get(ctx, name, metav1.GetOptions{})
	if err == nil {
		return false, nil
	}
	if !apierrors.IsNotFound(err) {
		return false, fmt.Errorf("Lease %s/%s を確かめられなかった: %w", namespace, name, err)
	}
	_, err = leases.Create(ctx, &coordinationv1.Lease{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace}}, metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) { // 読んだ後に、ほかが作った
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("Lease %s/%s を作れなかった: %w", namespace, name, err)
	}
	return true, nil
}
