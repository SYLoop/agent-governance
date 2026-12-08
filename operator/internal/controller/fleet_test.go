package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/yansigit/agent-governance/operator/api/v1alpha1"
	"github.com/yansigit/agent-governance/operator/internal/inventory"
)

var nsSeq atomic.Int64

func fixedAt() time.Time {
	return time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC)
}

type world struct {
	t        *testing.T
	ns       string
	name     string
	replicas int32
	now      time.Time
	r        *Reconciler
}

func newWorld(t *testing.T, replicas int32) *world {
	t.Helper()
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: fmt.Sprintf("fleet%d", nsSeq.Add(1))}}
	if err := k8sClient.Create(testCtx, ns); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = k8sClient.Delete(testCtx, ns)
	})
	w := &world{t: t, ns: ns.Name, name: "rig", replicas: replicas, now: fixedAt()}
	w.r = &Reconciler{
		Client: k8sClient,
		Scheme: scheme.Scheme,
		Now:    func() time.Time { return w.now },
	}
	return w
}

func (w *world) fleet(desired, release string, pause time.Duration) *v1alpha1.AgentFleet {
	return &v1alpha1.AgentFleet{
		ObjectMeta: metav1.ObjectMeta{Name: w.name, Namespace: w.ns},
		Spec: v1alpha1.AgentFleetSpec{
			DesiredVersion:  desired,
			Release:         release,
			BaselineVersion: "1.0.0",
			BaselineRelease: "6b.0",
			Replicas:        w.replicas,
			Image:           "example.invalid/endpoint:test",
			FleetSelector:   map[string]string{"fleet.agent-governance.dev/class": "lab"},
			Rollout: v1alpha1.RolloutPolicy{
				HealthWindow:      metav1.Duration{Duration: 30 * time.Second},
				PauseBetweenRings: metav1.Duration{Duration: pause},
				Rings: []v1alpha1.RingPolicy{
					{Name: "canary", IDs: []string{endpointID(w.name, 0)}},
					{Name: "25", Percent: 25},
					{Name: "100", Percent: 100},
				},
			},
		},
	}
}

func (w *world) create(fleet *v1alpha1.AgentFleet) {
	w.t.Helper()
	if err := k8sClient.Create(testCtx, fleet); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) reconcile() {
	w.t.Helper()
	if _, err := w.r.Reconcile(testCtx, ctrl.Request{NamespacedName: types.NamespacedName{Namespace: w.ns, Name: w.name}}); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) get() *v1alpha1.AgentFleet {
	w.t.Helper()
	fleet := &v1alpha1.AgentFleet{}
	if err := k8sClient.Get(testCtx, types.NamespacedName{Namespace: w.ns, Name: w.name}, fleet); err != nil {
		w.t.Fatal(err)
	}
	return fleet
}

func (w *world) version(ordinal int32) string {
	w.t.Helper()
	dep := &appsv1.Deployment{}
	err := k8sClient.Get(testCtx, types.NamespacedName{Namespace: w.ns, Name: endpointID(w.name, ordinal)}, dep)
	if err != nil {
		w.t.Fatal(err)
	}
	return dep.Spec.Template.Labels[v1alpha1.LabelVersion]
}

func (w *world) beatAll() {
	w.t.Helper()
	for i := int32(0); i < w.replicas; i++ {
		w.beat(endpointID(w.name, i), w.now)
	}
}

func (w *world) beat(id string, at time.Time) {
	w.t.Helper()
	ep := &v1alpha1.AgentEndpoint{}
	if err := k8sClient.Get(testCtx, types.NamespacedName{Namespace: w.ns, Name: id}, ep); err != nil {
		w.t.Fatal(err)
	}
	if ep.Annotations == nil {
		ep.Annotations = map[string]string{}
	}
	ep.Annotations[v1alpha1.AnnotationHeartbeat] = at.Format(time.RFC3339Nano)
	if err := k8sClient.Update(testCtx, ep); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) clearBeat(id string) {
	w.t.Helper()
	ep := &v1alpha1.AgentEndpoint{}
	if err := k8sClient.Get(testCtx, types.NamespacedName{Namespace: w.ns, Name: id}, ep); err != nil {
		w.t.Fatal(err)
	}
	delete(ep.Annotations, v1alpha1.AnnotationHeartbeat)
	if err := k8sClient.Update(testCtx, ep); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) setDesired(version, release string) {
	w.t.Helper()
	fleet := w.get()
	fleet.Spec.DesiredVersion = version
	fleet.Spec.Release = release
	if err := k8sClient.Update(testCtx, fleet); err != nil {
		w.t.Fatal(err)
	}
}

func requireCond(t *testing.T, fleet *v1alpha1.AgentFleet, typ string, status metav1.ConditionStatus, reason string) {
	t.Helper()
	got := meta.FindStatusCondition(fleet.Status.Conditions, typ)
	if got == nil {
		t.Fatalf("missing condition %s", typ)
	}
	if got.Status != status || got.Reason != reason {
		t.Fatalf("condition %s status %s reason %s, want %s %s", typ, got.Status, got.Reason, status, reason)
	}
}

func TestFleetConvergesRingByRing(t *testing.T) {
	w := newWorld(t, 8)
	w.create(w.fleet("1.1.0", "6b.1", 0))
	w.reconcile()
	for i := int32(0); i < 8; i++ {
		if got := w.version(i); got != "1.0.0" {
			t.Fatalf("endpoint %s version %s before heartbeats", endpointID(w.name, i), got)
		}
	}
	var deploys []string
	phase := ""
	for n := 0; n < 10; n++ {
		w.beatAll()
		w.reconcile()
		fleet := w.get()
		phase = fleet.Status.Phase
		deploys = nil
		for _, ev := range fleet.Status.Events {
			if ev.Kind == "deploy" {
				deploys = append(deploys, ev.Ring)
			}
		}
		if phase == "Available" {
			break
		}
	}
	if phase != "Available" {
		t.Fatalf("phase %s", phase)
	}
	if len(deploys) != 3 || deploys[0] != "canary" || deploys[1] != "25" || deploys[2] != "100" {
		t.Fatalf("deploy order %v", deploys)
	}
	rows := make([]inventory.Row, 0, 8)
	for _, ep := range w.get().Status.Endpoints {
		if ep.Version != "1.1.0" || ep.Release != "6b.1" || ep.Since == nil {
			t.Fatalf("inventory row %+v", ep)
		}
		rows = append(rows, inventory.Row{
			ID: ep.ID, Hostname: ep.Hostname, Version: ep.Version, Release: ep.Release, Since: ep.Since.Time,
		})
		if w.version(0) != "1.1.0" {
			t.Fatal("workload version drifted")
		}
	}
	text := inventory.Format(rows)
	if !containsAll(text, "rig-01", "1.1.0", "6b.1", "2026-12-08T01:00:00Z") {
		t.Fatalf("inventory text:\n%s", text)
	}
	requireCond(t, w.get(), v1alpha1.ConditionAvailable, metav1.ConditionTrue, "AllRingsPromoted")
	requireCond(t, w.get(), v1alpha1.ConditionProgressing, metav1.ConditionFalse, "RolloutComplete")
	requireCond(t, w.get(), v1alpha1.ConditionDegraded, metav1.ConditionFalse, "Healthy")
	w.reconcile()
	if w.version(7) != "1.1.0" || w.get().Status.Phase != "Available" {
		t.Fatal("available fleet changed on a second reconcile")
	}
}

func TestFailedHealthRollsBackAndStops(t *testing.T) {
	w := newWorld(t, 4)
	w.create(w.fleet("1.1.0", "6b.1", 0))
	w.reconcile()
	w.beatAll()
	w.reconcile()
	if w.version(0) != "1.1.0" || w.version(1) != "1.0.0" {
		t.Fatalf("canary %s next %s", w.version(0), w.version(1))
	}
	w.clearBeat(endpointID(w.name, 0))
	w.reconcile()
	fleet := w.get()
	if fleet.Status.Phase != "Degraded" || w.version(0) != "1.0.0" || w.version(1) != "1.0.0" {
		t.Fatalf("phase %s canary %s next %s", fleet.Status.Phase, w.version(0), w.version(1))
	}
	requireCond(t, fleet, v1alpha1.ConditionDegraded, metav1.ConditionTrue, "HealthGateFailed")
	var rolled bool
	for _, ev := range fleet.Status.Events {
		if ev.Kind == "rollback" && ev.Ring == "canary" {
			rolled = true
		}
		if ev.Kind == "deploy" && ev.Ring == "25" {
			t.Fatal("25 ring deployed after a failed canary")
		}
	}
	if !rolled {
		t.Fatalf("events %+v", fleet.Status.Events)
	}
	w.reconcile()
	if w.version(1) != "1.0.0" || w.get().Status.Phase != "Degraded" {
		t.Fatal("rollout continued after rollback")
	}
}

func TestPauseHoldsTheNextRing(t *testing.T) {
	w := newWorld(t, 4)
	w.create(w.fleet("1.1.0", "6b.1", time.Hour))
	w.reconcile()
	w.beatAll()
	w.reconcile()
	if w.version(0) != "1.1.0" || w.version(1) != "1.0.0" {
		t.Fatalf("before pause canary %s next %s", w.version(0), w.version(1))
	}
	w.now = w.now.Add(30 * time.Minute)
	w.beatAll()
	w.reconcile()
	if w.get().Status.ConfirmedRings != 0 || w.version(1) != "1.0.0" {
		t.Fatalf("ring advanced during pause: confirmed %d", w.get().Status.ConfirmedRings)
	}
	hold := w.get().Status.HoldUntil
	if hold == nil {
		t.Fatal("missing hold")
	}
	w.now = hold.Time
	w.beatAll()
	w.reconcile()
	if w.get().Status.ConfirmedRings != 1 || w.version(1) != "1.0.0" {
		t.Fatalf("confirm started the next ring: confirmed %d version %s", w.get().Status.ConfirmedRings, w.version(1))
	}
	w.beatAll()
	w.reconcile()
	if w.version(1) != "1.1.0" {
		t.Fatalf("next ring after pause: %s", w.version(1))
	}
}

func TestMidRolloutSpecChangeRecordsAbandon(t *testing.T) {
	w := newWorld(t, 4)
	w.create(w.fleet("1.1.0", "6b.1", time.Hour))
	w.reconcile()
	w.beatAll()
	w.reconcile()
	w.setDesired("1.2.0", "6b.2")
	w.beatAll()
	w.reconcile()
	fleet := w.get()
	if len(fleet.Status.Abandoned) != 1 || fleet.Status.Abandoned[0].Version != "1.1.0" || fleet.Status.Abandoned[0].Ring != "canary" {
		t.Fatalf("abandoned %+v", fleet.Status.Abandoned)
	}
	var saw bool
	for _, ev := range fleet.Status.Events {
		if ev.Kind == "abandoned" && ev.Ring == "canary" {
			saw = true
		}
	}
	if !saw {
		t.Fatalf("events %+v", fleet.Status.Events)
	}
	if w.version(0) != "1.2.0" || w.version(1) != "1.0.0" {
		t.Fatalf("new spec canary %s next %s", w.version(0), w.version(1))
	}
}

func TestControllerOutageKeepsWorkloadsUntilReconcile(t *testing.T) {
	w := newWorld(t, 4)
	w.create(w.fleet("1.1.0", "6b.1", time.Hour))
	w.reconcile()
	w.beatAll()
	w.reconcile()
	w.setDesired("1.2.0", "6b.2")
	if w.version(0) != "1.1.0" || w.version(1) != "1.0.0" {
		t.Fatal("workloads changed while the operator was not reconciling")
	}
	w.beatAll()
	w.reconcile()
	fleet := w.get()
	if fleet.Status.TargetVersion != "1.2.0" || len(fleet.Status.Abandoned) != 1 {
		t.Fatalf("restart did not adopt the spec: target %s abandoned %+v", fleet.Status.TargetVersion, fleet.Status.Abandoned)
	}
	if w.version(0) != "1.2.0" {
		t.Fatalf("restart left canary on %s", w.version(0))
	}
}

func TestControlPlaneReadFailureLeavesWorkloads(t *testing.T) {
	policyDoc := map[string]any{
		"release":           "6b.1",
		"desiredVersion":    "1.1.0",
		"baselineVersion":   "1.0.0",
		"baselineRelease":   "6b.0",
		"healthWindow":      "30s",
		"pauseBetweenRings": "1h",
		"rings": []map[string]any{
			{"name": "canary", "ids": []string{"rig-01"}},
			{"name": "25", "percent": 25},
			{"name": "100", "percent": 100},
		},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method", http.StatusMethodNotAllowed)
			return
		}
		_ = json.NewEncoder(w).Encode(policyDoc)
	}))
	w := newWorld(t, 4)
	fleet := w.fleet("9.9.9", "ignored", time.Hour)
	fleet.Spec.PolicyURL = srv.URL
	w.create(fleet)
	w.reconcile()
	w.beatAll()
	w.reconcile()
	if w.version(0) != "1.1.0" {
		t.Fatalf("policy url version %s", w.version(0))
	}
	if w.get().Status.PolicySource != "control-plane" {
		t.Fatalf("source %s", w.get().Status.PolicySource)
	}
	srv.Close()
	w.setDesired("1.2.0", "6b.2")
	w.reconcile()
	if w.version(0) != "1.1.0" || w.version(1) != "1.0.0" {
		t.Fatal("workloads changed while the control plane was unread")
	}
	requireCond(t, w.get(), v1alpha1.ConditionDegraded, metav1.ConditionTrue, "ControlPlaneUnavailable")
}

func TestPodHeartbeatIsObserved(t *testing.T) {
	w := newWorld(t, 1)
	fleet := w.fleet("1.1.0", "6b.1", 0)
	fleet.Spec.Rollout.Rings = []v1alpha1.RingPolicy{{Name: "canary", IDs: []string{endpointID(w.name, 0)}}}
	w.create(fleet)
	w.reconcile()
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "beat",
			Namespace: w.ns,
			Labels: map[string]string{
				v1alpha1.LabelFleet:    w.name,
				v1alpha1.LabelEndpoint: endpointID(w.name, 0),
			},
			Annotations: map[string]string{
				v1alpha1.AnnotationHeartbeat: w.now.Format(time.RFC3339Nano),
			},
		},
		Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "endpoint", Image: "example.invalid/endpoint:test"}}},
	}
	if err := k8sClient.Create(testCtx, pod); err != nil {
		t.Fatal(err)
	}
	w.reconcile()
	if w.version(0) != "1.1.0" {
		t.Fatalf("pod heartbeat did not promote: %s", w.version(0))
	}
}

func TestDrainOnDelete(t *testing.T) {
	w := newWorld(t, 2)
	fleet := w.fleet("1.1.0", "6b.1", 0)
	fleet.Spec.Rollout.Rings = []v1alpha1.RingPolicy{{Name: "all", Percent: 100}}
	w.create(fleet)
	w.reconcile()
	if err := k8sClient.Delete(testCtx, w.get()); err != nil {
		t.Fatal(err)
	}
	w.reconcile()
	err := k8sClient.Get(testCtx, types.NamespacedName{Namespace: w.ns, Name: w.name}, &v1alpha1.AgentFleet{})
	if !apierrors.IsNotFound(err) {
		t.Fatalf("fleet after drain: %v", err)
	}
	var deps appsv1.DeploymentList
	if err := k8sClient.List(testCtx, &deps, client.InNamespace(w.ns)); err != nil {
		t.Fatal(err)
	}
	if len(deps.Items) != 0 {
		t.Fatalf("deployments left: %d", len(deps.Items))
	}
	var eps v1alpha1.AgentEndpointList
	if err := k8sClient.List(testCtx, &eps, client.InNamespace(w.ns)); err != nil {
		t.Fatal(err)
	}
	if len(eps.Items) != 0 {
		t.Fatalf("endpoints left: %d", len(eps.Items))
	}
}

func containsAll(text string, parts ...string) bool {
	for _, part := range parts {
		if !strings.Contains(text, part) {
			return false
		}
	}
	return true
}
