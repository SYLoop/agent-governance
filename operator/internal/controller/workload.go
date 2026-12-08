package controller

import (
	"context"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	"github.com/yansigit/agent-governance/operator/api/v1alpha1"
	"github.com/yansigit/agent-governance/operator/internal/policy"
	"github.com/yansigit/agent-governance/ops/rollout"
)

func (r *Reconciler) drain(ctx context.Context, fleet *v1alpha1.AgentFleet) error {
	if err := r.deleteLabeled(ctx, fleet, &appsv1.DeploymentList{}); err != nil {
		return err
	}
	return r.deleteLabeled(ctx, fleet, &v1alpha1.AgentEndpointList{})
}

func (r *Reconciler) deleteLabeled(ctx context.Context, fleet *v1alpha1.AgentFleet, list client.ObjectList) error {
	if err := r.List(ctx, list, r.listOpts(fleet)...); err != nil {
		return err
	}
	items := listed(list)
	for _, obj := range items {
		if err := ignoreNotFound(r.Delete(ctx, obj)); err != nil {
			return err
		}
	}
	return nil
}

func listed(list client.ObjectList) []client.Object {
	switch l := list.(type) {
	case *appsv1.DeploymentList:
		out := make([]client.Object, len(l.Items))
		for i := range l.Items {
			out[i] = &l.Items[i]
		}
		return out
	case *v1alpha1.AgentEndpointList:
		out := make([]client.Object, len(l.Items))
		for i := range l.Items {
			out[i] = &l.Items[i]
		}
		return out
	default:
		return nil
	}
}

func (r *Reconciler) listOpts(fleet *v1alpha1.AgentFleet) []client.ListOption {
	return []client.ListOption{
		client.InNamespace(fleet.Namespace),
		client.MatchingLabels{v1alpha1.LabelFleet: fleet.Name},
	}
}

func (r *Reconciler) ensureEndpoints(ctx context.Context, fleet *v1alpha1.AgentFleet, doc policy.Document) error {
	want := map[string]struct{}{}
	for i := int32(0); i < fleet.Spec.Replicas; i++ {
		id := endpointID(fleet.Name, i)
		want[id] = struct{}{}
		if err := r.ensureEndpoint(ctx, fleet, doc, id); err != nil {
			return err
		}
		if err := r.ensureDeployment(ctx, fleet, id, doc.BaselineVersion, doc.BaselineRelease); err != nil {
			return err
		}
	}
	return r.deleteExtra(ctx, fleet, want)
}

func (r *Reconciler) ensureEndpoint(ctx context.Context, fleet *v1alpha1.AgentFleet, doc policy.Document, id string) error {
	ep := &v1alpha1.AgentEndpoint{}
	err := r.Get(ctx, client.ObjectKey{Namespace: fleet.Namespace, Name: id}, ep)
	if apierrors.IsNotFound(err) {
		ep = &v1alpha1.AgentEndpoint{
			ObjectMeta: metav1.ObjectMeta{
				Name:      id,
				Namespace: fleet.Namespace,
				Labels:    baseLabels(fleet, id, doc.BaselineVersion, doc.BaselineRelease),
			},
			Spec: v1alpha1.AgentEndpointSpec{Fleet: fleet.Name},
		}
		if err := controllerutil.SetControllerReference(fleet, ep, r.Scheme); err != nil {
			return err
		}
		return r.Create(ctx, ep)
	}
	return err
}

func (r *Reconciler) ensureDeployment(ctx context.Context, fleet *v1alpha1.AgentFleet, id, version, release string) error {
	dep := &appsv1.Deployment{}
	err := r.Get(ctx, client.ObjectKey{Namespace: fleet.Namespace, Name: id}, dep)
	if apierrors.IsNotFound(err) {
		dep = workload(fleet, id, version, release)
		if err := controllerutil.SetControllerReference(fleet, dep, r.Scheme); err != nil {
			return err
		}
		return r.Create(ctx, dep)
	}
	return err
}

func (r *Reconciler) deleteExtra(ctx context.Context, fleet *v1alpha1.AgentFleet, want map[string]struct{}) error {
	var deps appsv1.DeploymentList
	if err := r.List(ctx, &deps, r.listOpts(fleet)...); err != nil {
		return err
	}
	for i := range deps.Items {
		if _, ok := want[deps.Items[i].Name]; ok {
			continue
		}
		if err := ignoreNotFound(r.Delete(ctx, &deps.Items[i])); err != nil {
			return err
		}
	}
	var eps v1alpha1.AgentEndpointList
	if err := r.List(ctx, &eps, r.listOpts(fleet)...); err != nil {
		return err
	}
	for i := range eps.Items {
		if _, ok := want[eps.Items[i].Name]; ok {
			continue
		}
		if err := ignoreNotFound(r.Delete(ctx, &eps.Items[i])); err != nil {
			return err
		}
	}
	return nil
}

func (r *Reconciler) observe(ctx context.Context, fleet *v1alpha1.AgentFleet, doc policy.Document) (policy.State, error) {
	state := statusToState(fleet.Status)
	var pods corev1.PodList
	if err := r.List(ctx, &pods, r.listOpts(fleet)...); err != nil {
		return policy.State{}, err
	}
	known := map[string]v1alpha1.EndpointInventory{}
	for _, row := range fleet.Status.Endpoints {
		known[row.ID] = row
	}
	members := make([]policy.Member, 0, fleet.Spec.Replicas)
	for i := int32(0); i < fleet.Spec.Replicas; i++ {
		id := endpointID(fleet.Name, i)
		ep := &v1alpha1.AgentEndpoint{}
		if err := r.Get(ctx, client.ObjectKey{Namespace: fleet.Namespace, Name: id}, ep); err != nil {
			return policy.State{}, err
		}
		version := doc.BaselineVersion
		release := doc.BaselineRelease
		since := r.now()
		var prevV, prevR, ring string
		if row, ok := known[id]; ok && row.Version != "" {
			version = row.Version
			release = row.Release
			prevV = row.PreviousVersion
			prevR = row.PreviousRelease
			ring = row.Ring
			if row.Since != nil {
				since = row.Since.Time
			}
		}
		members = append(members, policy.Member{
			ID: id, Hostname: id, Version: version, Release: release, Since: since,
			LastHeartbeat:   heartbeat(ep, pods.Items),
			PreviousVersion: prevV, PreviousRelease: prevR, Ring: ring,
		})
	}
	state.Members = members
	return state, nil
}

func heartbeat(ep *v1alpha1.AgentEndpoint, pods []corev1.Pod) time.Time {
	if t, ok := parseTime(ep.Annotations[v1alpha1.AnnotationHeartbeat]); ok {
		return t
	}
	for i := range pods {
		if pods[i].Labels[v1alpha1.LabelEndpoint] != ep.Name {
			continue
		}
		if t, ok := parseTime(pods[i].Annotations[v1alpha1.AnnotationHeartbeat]); ok {
			return t
		}
	}
	return time.Time{}
}

func parseTime(raw string) (time.Time, bool) {
	if raw == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t, true
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, true
	}
	return time.Time{}, false
}

func (r *Reconciler) applyMembers(ctx context.Context, fleet *v1alpha1.AgentFleet, state policy.State) error {
	healthy := healthFromEvents(state.Events)
	for _, member := range state.Members {
		if err := r.syncDeployment(ctx, fleet, member); err != nil {
			return err
		}
		if err := r.syncEndpointStatus(ctx, fleet, member, healthy[member.ID]); err != nil {
			return err
		}
	}
	return nil
}

func healthFromEvents(events []rollout.Event) map[string]*bool {
	out := map[string]*bool{}
	for _, ev := range events {
		var healthy bool
		switch ev.Kind {
		case "healthy":
			healthy = true
		case "rollback":
			healthy = false
		default:
			continue
		}
		for _, id := range ev.Endpoints {
			v := healthy
			out[id] = &v
		}
	}
	return out
}

func (r *Reconciler) syncDeployment(ctx context.Context, fleet *v1alpha1.AgentFleet, member policy.Member) error {
	dep := &appsv1.Deployment{}
	if err := r.Get(ctx, client.ObjectKey{Namespace: fleet.Namespace, Name: member.ID}, dep); err != nil {
		if !apierrors.IsNotFound(err) {
			return err
		}
		dep = workload(fleet, member.ID, member.Version, member.Release)
		if err := controllerutil.SetControllerReference(fleet, dep, r.Scheme); err != nil {
			return err
		}
		return r.Create(ctx, dep)
	}
	want := workload(fleet, member.ID, member.Version, member.Release)
	if deploymentMatches(dep, want) {
		return nil
	}
	dep.Labels = want.Labels
	dep.Spec.Template.Labels = want.Spec.Template.Labels
	dep.Spec.Template.Spec.Containers = want.Spec.Template.Spec.Containers
	return r.Update(ctx, dep)
}

func (r *Reconciler) syncEndpointStatus(ctx context.Context, fleet *v1alpha1.AgentFleet, member policy.Member, healthy *bool) error {
	ep := &v1alpha1.AgentEndpoint{}
	if err := r.Get(ctx, client.ObjectKey{Namespace: fleet.Namespace, Name: member.ID}, ep); err != nil {
		return err
	}
	labels := baseLabels(fleet, member.ID, member.Version, member.Release)
	changed := false
	if ep.Spec.Fleet != fleet.Name {
		ep.Spec.Fleet = fleet.Name
		changed = true
	}
	if !labelsEqual(ep.Labels, labels) {
		ep.Labels = labels
		changed = true
	}
	if changed {
		if err := r.Update(ctx, ep); err != nil {
			return err
		}
	}
	ep.Status.Hostname = member.Hostname
	ep.Status.Version = member.Version
	ep.Status.Release = member.Release
	ep.Status.Since = metaTime(member.Since)
	ep.Status.LastHeartbeat = metaTime(member.LastHeartbeat)
	ep.Status.Ring = member.Ring
	if healthy != nil {
		ep.Status.Healthy = healthy
	}
	return r.Status().Update(ctx, ep)
}

func workload(fleet *v1alpha1.AgentFleet, id, version, release string) *appsv1.Deployment {
	labels := baseLabels(fleet, id, version, release)
	replicas := int32(1)
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      id,
			Namespace: fleet.Namespace,
			Labels:    labels,
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{
				MatchLabels: map[string]string{v1alpha1.LabelEndpoint: id},
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{
						Name:  "endpoint",
						Image: imageOf(fleet),
						Env: []corev1.EnvVar{{
							Name:  "AGENT_VERSION",
							Value: version,
						}},
					}},
				},
			},
		},
	}
}

func deploymentMatches(have, want *appsv1.Deployment) bool {
	if !labelsEqual(have.Spec.Template.Labels, want.Spec.Template.Labels) {
		return false
	}
	if len(have.Spec.Template.Spec.Containers) != 1 || len(want.Spec.Template.Spec.Containers) != 1 {
		return false
	}
	got := have.Spec.Template.Spec.Containers[0]
	need := want.Spec.Template.Spec.Containers[0]
	if got.Image != need.Image {
		return false
	}
	if len(got.Env) != 1 || got.Env[0].Name != "AGENT_VERSION" || got.Env[0].Value != need.Env[0].Value {
		return false
	}
	return true
}

func baseLabels(fleet *v1alpha1.AgentFleet, id, version, release string) map[string]string {
	out := map[string]string{
		v1alpha1.LabelFleet:            fleet.Name,
		v1alpha1.LabelEndpoint:         id,
		v1alpha1.LabelVersion:          version,
		v1alpha1.LabelRelease:          release,
		"app.kubernetes.io/name":       appName,
		"app.kubernetes.io/managed-by": managedBy,
	}
	for k, v := range fleet.Spec.FleetSelector {
		out[k] = v
	}
	return out
}

func labelsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func imageOf(fleet *v1alpha1.AgentFleet) string {
	if fleet.Spec.Image != "" {
		return fleet.Spec.Image
	}
	return v1alpha1.DefaultImage
}

func metaTime(t time.Time) *metav1.Time {
	if t.IsZero() {
		return nil
	}
	mt := metav1.NewTime(t)
	return &mt
}
