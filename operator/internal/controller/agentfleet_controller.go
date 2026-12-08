package controller

import (
	"context"
	"fmt"
	"net/http"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/tools/events"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	"github.com/yansigit/agent-governance/operator/api/v1alpha1"
	"github.com/yansigit/agent-governance/operator/internal/policy"
	"github.com/yansigit/agent-governance/ops/rollout"
)

const (
	managedBy = "agent-fleet-operator"
	appName   = "agent-endpoint"
)

// Reconciler executes AgentFleet resources. Ring membership, heartbeat health,
// and rollback come from the control-plane rollout package.
type Reconciler struct {
	client.Client
	Scheme   *runtime.Scheme
	Recorder events.EventRecorder
	HTTP     *http.Client
	Now      func() time.Time
}

// SetupWithManager registers the controller for AgentFleet and the objects it owns.
func (r *Reconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&v1alpha1.AgentFleet{}).
		Owns(&v1alpha1.AgentEndpoint{}).
		Owns(&appsv1.Deployment{}).
		Named("agentfleet").
		Complete(r)
}

// Reconcile makes the cluster match the fleet spec using one control-plane decision per call.
func (r *Reconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	fleet := &v1alpha1.AgentFleet{}
	if err := r.Get(ctx, req.NamespacedName, fleet); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if !fleet.DeletionTimestamp.IsZero() {
		if controllerutil.ContainsFinalizer(fleet, v1alpha1.FinalizerDrain) {
			if err := r.drain(ctx, fleet); err != nil {
				return ctrl.Result{}, err
			}
			controllerutil.RemoveFinalizer(fleet, v1alpha1.FinalizerDrain)
			if err := r.Update(ctx, fleet); err != nil {
				return ctrl.Result{}, err
			}
		}
		return ctrl.Result{}, nil
	}
	if controllerutil.AddFinalizer(fleet, v1alpha1.FinalizerDrain) {
		if err := r.Update(ctx, fleet); err != nil {
			return ctrl.Result{}, err
		}
	}

	doc, source, err := r.policyDocument(ctx, fleet)
	if err != nil {
		r.event(fleet, corev1.EventTypeWarning, "ControlPlaneUnavailable", "control plane policy read failed; last applied workloads were left in place")
		return r.mark(ctx, fleet, v1alpha1.ConditionDegraded, metav1.ConditionTrue, "ControlPlaneUnavailable", "control plane policy read failed; last applied workloads were left in place", 15*time.Second, false)
	}
	if fleet.Spec.Replicas < 1 {
		return r.mark(ctx, fleet, v1alpha1.ConditionDegraded, metav1.ConditionTrue, "InvalidPolicy", "replicas must be positive", time.Minute, true)
	}
	if err := policy.Validate(doc); err != nil {
		return r.mark(ctx, fleet, v1alpha1.ConditionDegraded, metav1.ConditionTrue, "InvalidPolicy", err.Error(), time.Minute, true)
	}
	if err := r.ensureEndpoints(ctx, fleet, doc); err != nil {
		return ctrl.Result{}, err
	}
	state, err := r.observe(ctx, fleet, doc)
	if err != nil {
		return ctrl.Result{}, err
	}
	beforeAbandoned := len(state.Abandoned)
	next, err := policy.Step(r.now(), doc, state)
	if err != nil {
		return r.mark(ctx, fleet, v1alpha1.ConditionDegraded, metav1.ConditionTrue, "InvalidPolicy", err.Error(), time.Minute, true)
	}
	if err := r.applyMembers(ctx, fleet, next); err != nil {
		return ctrl.Result{}, err
	}
	if err := r.writeStatus(ctx, fleet, next, source, beforeAbandoned); err != nil {
		return ctrl.Result{}, err
	}
	if next.Phase == policy.PhaseProgressing {
		after := 5 * time.Second
		if next.Holding && !next.HoldUntil.IsZero() {
			if d := next.HoldUntil.Sub(r.now()); d > 0 {
				after = d
			}
		}
		return ctrl.Result{RequeueAfter: after}, nil
	}
	return ctrl.Result{}, nil
}

func (r *Reconciler) httpClient() *http.Client {
	if r.HTTP != nil {
		return r.HTTP
	}
	return &http.Client{Timeout: 5 * time.Second}
}

func (r *Reconciler) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *Reconciler) policyDocument(ctx context.Context, fleet *v1alpha1.AgentFleet) (policy.Document, string, error) {
	if fleet.Spec.PolicyURL == "" {
		return documentFromSpec(fleet), "spec", nil
	}
	doc, err := policy.Read(ctx, r.httpClient(), fleet.Spec.PolicyURL)
	if err != nil {
		return policy.Document{}, "", err
	}
	return doc, "control-plane", nil
}

func documentFromSpec(fleet *v1alpha1.AgentFleet) policy.Document {
	doc := policy.Document{
		Release:           fleet.Spec.Release,
		DesiredVersion:    fleet.Spec.DesiredVersion,
		BaselineVersion:   fleet.Spec.BaselineVersion,
		BaselineRelease:   fleet.Spec.BaselineRelease,
		HealthWindow:      fleet.Spec.Rollout.HealthWindow.Duration,
		PauseBetweenRings: fleet.Spec.Rollout.PauseBetweenRings.Duration,
	}
	for _, ring := range fleet.Spec.Rollout.Rings {
		doc.Rings = append(doc.Rings, rollout.Ring{
			Name:    ring.Name,
			IDs:     append([]string{}, ring.IDs...),
			Percent: ring.Percent,
		})
	}
	return doc
}

func (r *Reconciler) mark(ctx context.Context, fleet *v1alpha1.AgentFleet, cond string, status metav1.ConditionStatus, reason, message string, after time.Duration, observe bool) (ctrl.Result, error) {
	fleet.Status.Reason = message
	if observe {
		fleet.Status.ObservedGeneration = fleet.Generation
		fleet.Status.Phase = policy.PhaseDegraded
	}
	meta.SetStatusCondition(&fleet.Status.Conditions, metav1.Condition{
		Type:               cond,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: fleet.Generation,
	})
	if err := r.Status().Update(ctx, fleet); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{RequeueAfter: after}, nil
}

func (r *Reconciler) event(obj runtime.Object, eventType, reason, message string) {
	if r.Recorder == nil {
		return
	}
	r.Recorder.Eventf(obj, nil, eventType, reason, reason, "%s", message)
}

func endpointID(fleet string, ordinal int32) string {
	return fmt.Sprintf("%s-%02d", fleet, ordinal+1)
}

func ignoreNotFound(err error) error {
	if apierrors.IsNotFound(err) {
		return nil
	}
	return err
}
