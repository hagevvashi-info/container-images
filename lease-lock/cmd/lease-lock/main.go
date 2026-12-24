// lease-lock は、Kubernetes の Lease 1 つを「持ち主が 1 人だけの排他の権利」として、クラスタの Pod から取る・手放す・見張る。
//
//	lease-lock acquire --namespace NS --lease NAME --annotation-prefix P --holder H --hold-seconds N --wait-seconds N
//	lease-lock release --namespace NS --lease NAME --annotation-prefix P --holder H
//	lease-lock watch   --namespace NS --lease NAME --annotation-prefix P --holder H --workflow-namespace WNS --workflow W
//	lease-lock stay    --namespace NS --lease NAME --annotation-prefix P --holder H
//	lease-lock ensure  --namespace NS --lease NAME
//
// kube-apiserver には Pod の ServiceAccount で接続する（rest.InClusterConfig）。
// 終了コード：0 成功、1 失敗、2 引数の誤り、3 ほかの持ち主がいるまま待つ上限を過ぎた（acquire）。
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/hagevvashi-info/container-images/lease-lock/internal/lock"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

func usage() {
	fmt.Fprintln(os.Stderr, "使い方: lease-lock {acquire|release|watch|stay|ensure} [引数]（lease-lock <操作> -h で引数の一覧）")
	os.Exit(2)
}

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	op := os.Args[1]
	fs := flag.NewFlagSet(op, flag.ExitOnError)
	namespace := fs.String("namespace", "", "Lease の名前空間（必須）")
	name := fs.String("lease", "", "Lease の名前（必須）")
	prefix := fs.String("annotation-prefix", "", "注記の名前の接頭辞。例 example.com/（ensure 以外で必須）")
	holder := fs.String("holder", "", "持ち主の名前（ensure 以外で必須）")
	hold := fs.Int("hold-seconds", 0, "acquire：持つ期限の秒数")
	wait := fs.Int("wait-seconds", 0, "acquire：ほかの持ち主がいるときに待つ上限の秒数")
	interval := fs.Int("interval", 0, "読み直す間隔の秒数（既定は acquire 15、watch 30）")
	holderStale := fs.Int("holder-stale-seconds", 300, "acquire：ほかの持ち主の生存の印がこの秒数変わらなければ、止まったものとして取る")
	wfNamespace := fs.String("workflow-namespace", "", "watch：止める Workflow の名前空間（必須）")
	workflow := fs.String("workflow", "", "watch：止める Workflow の名前（必須）")
	agentStale := fs.Int("agent-stale-seconds", 180, "watch：見張られる側の生存の印がこの秒数変わらなければ、止まったものとして手放す")
	agentFirst := fs.Int("agent-first-seconds", 0, "watch：見張られる側の生存の印が、見張りを始めてからこの秒数一度も変わらなければ、動いていないものとして手放す（0 なら見ない）")
	_ = fs.Parse(os.Args[2:])

	need := func(v *string, flagName string) {
		if *v == "" {
			fmt.Fprintf(os.Stderr, "--%s を指定してください\n", flagName)
			os.Exit(2)
		}
	}
	need(namespace, "namespace")
	need(name, "lease")
	if op != "ensure" {
		need(prefix, "annotation-prefix")
		need(holder, "holder")
	}

	cfg, err := rest.InClusterConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "kube-apiserver に接続できない: %v\n", err)
		os.Exit(1)
	}
	cs, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "クライアントを作れない: %v\n", err)
		os.Exit(1)
	}
	ctx := context.Background()
	leases := cs.CoordinationV1().Leases(*namespace)
	logf := func(format string, args ...any) {
		fmt.Printf("%s %s\n", time.Now().UTC().Format("15:04:05Z"), fmt.Sprintf(format, args...))
	}

	if op == "ensure" {
		created, err := lock.Ensure(ctx, leases, *namespace, *name)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if created {
			logf("Lease %s/%s は無かったので、持ち主なしで作った", *namespace, *name)
		} else {
			logf("Lease %s/%s はもうある（何もしない）", *namespace, *name)
		}
		return
	}

	r := &lock.Runner{
		Leases:      leases,
		Name:        *name,
		Annotations: lock.NewAnnotations(*prefix),
		Now:         time.Now,
		Sleep:       time.Sleep,
		Logf:        logf,
	}
	sec := func(n int) time.Duration { return time.Duration(n) * time.Second }
	every := func(def int) time.Duration {
		if *interval > 0 {
			return sec(*interval)
		}
		return sec(def)
	}

	switch op {
	case "acquire":
		if *hold <= 0 {
			fmt.Fprintln(os.Stderr, "--hold-seconds を 1 以上で指定してください")
			os.Exit(2)
		}
		code, err := r.Acquire(ctx, *holder, sec(*hold), sec(*wait), every(15), sec(*holderStale))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(code)
	case "release":
		err = r.Release(ctx, *holder)
	case "stay":
		err = r.Stay(ctx, *holder)
	case "watch":
		need(wfNamespace, "workflow-namespace")
		need(workflow, "workflow")
		dyn, derr := dynamic.NewForConfig(cfg)
		if derr != nil {
			fmt.Fprintf(os.Stderr, "クライアントを作れない: %v\n", derr)
			os.Exit(1)
		}
		r.Dynamic = dyn
		err = r.Watch(ctx, *holder, *wfNamespace, *workflow, every(30), sec(*agentStale), sec(*agentFirst))
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
