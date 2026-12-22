// Package lock は、Kubernetes の Lease 1 つを「持ち主が 1 人だけの排他の権利」として使う。
//
// 権利の持ち主は spec.holderIdentity、期限は renewTime（無ければ acquireTime）＋ leaseDurationSeconds。
// 持ち主は注記「<接頭辞>holder-seen」に「<持ち主> <時刻>」を書き続ける（持ち主の生存の印）。読む側は、印の値が
// 自分の時計で決めた時間変わらなければ、持ち主は止まったものとして扱う。時刻の値は比べず「変わったか」だけを見るので、
// 書く側と読む側の時計の差に頼らない。印の無い持ち主は、期限だけで決まる。
//
// 注記の名前の接頭辞・名前空間・Lease の名前は、使う側が引数で渡す（この道具は使う側の名前を知らない）。
package lock

import (
	"fmt"
	"strings"
	"time"

	coordinationv1 "k8s.io/api/coordination/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Annotations は、権利の注記の名前（使う側の接頭辞＋決まった名前）。
type Annotations struct {
	Stop       string // 人が「止めてほしい」と書く
	HolderSeen string // 持ち主の生存の印
	AgentSeen  string // 見張られる側（エージェント）の生存の印
}

// NewAnnotations は接頭辞（例 "example.com/"）から注記の名前を作る。
func NewAnnotations(prefix string) Annotations {
	return Annotations{
		Stop:       prefix + "stop-requested",
		HolderSeen: prefix + "holder-seen",
		AgentSeen:  prefix + "agent-seen",
	}
}

// CurrentHolder は期限内の持ち主の名前。いない（空・期限切れ・期限が読めない）なら "" 。
func CurrentHolder(l *coordinationv1.Lease, now time.Time) string {
	s := l.Spec
	if s.HolderIdentity == nil || *s.HolderIdentity == "" {
		return ""
	}
	var renew time.Time
	switch {
	case s.RenewTime != nil:
		renew = s.RenewTime.Time
	case s.AcquireTime != nil:
		renew = s.AcquireTime.Time
	default:
		return ""
	}
	if s.LeaseDurationSeconds == nil || *s.LeaseDurationSeconds <= 0 {
		return ""
	}
	if !renew.Add(time.Duration(*s.LeaseDurationSeconds) * time.Second).After(now) {
		return ""
	}
	return *s.HolderIdentity
}

// HeartbeatValue は持ち主の生存の印の値（「<持ち主> <UTC の時刻>」）。
func HeartbeatValue(holder string, now time.Time) string {
	return fmt.Sprintf("%s %s", holder, now.UTC().Format("2006-01-02T15:04:05.000000Z"))
}

// HeartbeatOf は holder の生存の印の値。印が無いか、ほかの持ち主の印なら "" 。
func (a Annotations) HeartbeatOf(l *coordinationv1.Lease, holder string) string {
	v := l.Annotations[a.HolderSeen]
	if !strings.HasPrefix(v, holder+" ") {
		return ""
	}
	return v
}

// Taken は、l を holder が今から hold 持つ形にした写し（止めてほしいの注記は消し、持ち主の生存の印を書く）。
func (a Annotations) Taken(l *coordinationv1.Lease, holder string, hold time.Duration, now time.Time) *coordinationv1.Lease {
	n := l.DeepCopy()
	mt := metav1.NewMicroTime(now)
	if n.Spec.HolderIdentity == nil || *n.Spec.HolderIdentity != holder || CurrentHolder(l, now) != holder {
		n.Spec.AcquireTime = &mt
	}
	h := holder
	secs := int32(hold / time.Second)
	n.Spec.HolderIdentity = &h
	n.Spec.RenewTime = &mt
	n.Spec.LeaseDurationSeconds = &secs
	if n.Annotations == nil {
		n.Annotations = map[string]string{}
	}
	delete(n.Annotations, a.Stop)
	n.Annotations[a.HolderSeen] = HeartbeatValue(holder, now)
	return n
}

// Released は、持ち主を空にした写し（持ち主の生存の印と止めてほしいの注記も消す）。
func (a Annotations) Released(l *coordinationv1.Lease) *coordinationv1.Lease {
	n := l.DeepCopy()
	n.Spec = coordinationv1.LeaseSpec{}
	delete(n.Annotations, a.Stop)
	delete(n.Annotations, a.HolderSeen)
	return n
}

// Beaten は、holder の生存の印を now にした写し。
func (a Annotations) Beaten(l *coordinationv1.Lease, holder string, now time.Time) *coordinationv1.Lease {
	n := l.DeepCopy()
	if n.Annotations == nil {
		n.Annotations = map[string]string{}
	}
	n.Annotations[a.HolderSeen] = HeartbeatValue(holder, now)
	return n
}

// Unpinned は、持ち主の生存の印を消した写し（期限だけで切れる持ち方にする）。
func (a Annotations) Unpinned(l *coordinationv1.Lease) *coordinationv1.Lease {
	n := l.DeepCopy()
	delete(n.Annotations, a.HolderSeen)
	return n
}

// StopRequested は、holder が持ち主のときに、止めてほしいの注記が書かれているか。
func (a Annotations) StopRequested(l *coordinationv1.Lease, holder string, now time.Time) bool {
	return CurrentHolder(l, now) == holder && l.Annotations[a.Stop] != ""
}

// Unchanged は、値が最後に変わってからの時間を数える。
type Unchanged struct {
	value   *string
	since   time.Time
	Changes int // 最初に見た後に値が変わった回数
}

// Observe は value を見た時刻 t を記録し、値が最後に変わってからの時間を返す。
func (u *Unchanged) Observe(value string, t time.Time) time.Duration {
	if u.value == nil || *u.value != value {
		if u.value != nil {
			u.Changes++
		}
		v := value
		u.value, u.since = &v, t
	}
	return t.Sub(u.since)
}
