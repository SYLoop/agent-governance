package controller

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/yansigit/agent-governance/operator/api/v1alpha1"
	"github.com/yansigit/agent-governance/operator/internal/policy"
)

func (r *Reconciler) writeStatus(ctx context.Context, fleet *v1alpha1.AgentFleet, state policy.State, source string, beforeAbandoned int) error {
	st := &fleet.Status
	st.Phase = state.Phase
	st.Reason = state.Reason
	st.TargetVersion = state.TargetVersion
	st.Release = state.Release
	st.ConfirmedRings = state.Confirmed
	st.Holding = state.Holding
	st.HoldIndex = state.HoldIndex
	st.HoldUntil = metaTime(state.HoldUntil)
	st.PolicySource = source
	st.ObservedGeneration = fleet.Generation
	st.Rings = ringStatus(state)
	st.Endpoints = endpointStatus(state)
	st.Abandoned = abandonedStatus(state)
	if len(state.Abandoned) > beforeAbandoned {
		for _, abandoned := range state.Abandoned[beforeAbandoned:] {
			st.Events = append(st.Events, v1alpha1.FleetEvent{
				At:     metav1.NewTime(abandoned.At),
				Kind:   "abandoned",
				Ring:   abandoned.Ring,
				Detail: abandoned.Version + ": " + abandoned.Reason,
			})
			r.event(fleet, corev1.EventTypeNormal, "RolloutAbandoned",
				fmt.Sprintf("abandoned rollout of %s at ring %s; new spec wins", abandoned.Version, abandoned.Ring))
		}
	}
	for _, ev := range state.Events {
		at := ev.At
		if at.IsZero() {
			at = r.now()
		}
		st.Events = append(st.Events, v1alpha1.FleetEvent{
			At:     metav1.NewTime(at),
			Kind:   ev.Kind,
			Ring:   ev.Ring,
			Detail: ev.Detail,
		})
		reason, eventType := "RingEvent", corev1.EventTypeNormal
		switch ev.Kind {
		case "deploy":
			reason = "RingDeployed"
		case "healthy":
			reason = "RingHealthy"
		case "rollback":
			reason = "RingRolledBack"
			eventType = corev1.EventTypeWarning
		}
		r.event(fleet, eventType, reason, ev.Kind+" "+ev.Ring)
	}
	if len(st.Events) > 32 {
		st.Events = append([]v1alpha1.FleetEvent(nil), st.Events[len(st.Events)-32:]...)
	}
	setConditions(fleet, state)
	return r.Status().Update(ctx, fleet)
}

func setConditions(fleet *v1alpha1.AgentFleet, state policy.State) {
	gen := fleet.Generation
	switch state.Phase {
	case policy.PhaseAvailable:
		putCondition(fleet, v1alpha1.ConditionAvailable, metav1.ConditionTrue, "AllRingsPromoted", state.Reason, gen)
		putCondition(fleet, v1alpha1.ConditionProgressing, metav1.ConditionFalse, "RolloutComplete", state.Reason, gen)
		putCondition(fleet, v1alpha1.ConditionDegraded, metav1.ConditionFalse, "Healthy", state.Reason, gen)
	case policy.PhaseDegraded:
		putCondition(fleet, v1alpha1.ConditionAvailable, metav1.ConditionFalse, "NotAvailable", state.Reason, gen)
		putCondition(fleet, v1alpha1.ConditionProgressing, metav1.ConditionFalse, "RolloutStopped", state.Reason, gen)
		putCondition(fleet, v1alpha1.ConditionDegraded, metav1.ConditionTrue, "HealthGateFailed", state.Reason, gen)
	default:
		putCondition(fleet, v1alpha1.ConditionAvailable, metav1.ConditionFalse, "NotAvailable", state.Reason, gen)
		putCondition(fleet, v1alpha1.ConditionProgressing, metav1.ConditionTrue, progressingReason(state.Reason), state.Reason, gen)
		putCondition(fleet, v1alpha1.ConditionDegraded, metav1.ConditionFalse, "Healthy", state.Reason, gen)
	}
}

func putCondition(fleet *v1alpha1.AgentFleet, typ string, status metav1.ConditionStatus, reason, message string, gen int64) {
	if reason == "" {
		reason = "Progressing"
	}
	if message == "" {
		message = reason
	}
	meta.SetStatusCondition(&fleet.Status.Conditions, metav1.Condition{
		Type:               typ,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: gen,
	})
}

func progressingReason(reason string) string {
	switch reason {
	case "deployed ring":
		return "RingDeployed"
	case "pause between rings":
		return "PauseBetweenRings"
	case "health gate waiting":
		return "HealthGateWaiting"
	case "ring healthy":
		return "RingHealthy"
	case "all rings on desired version":
		return "AllRingsPromoted"
	default:
		return "Progressing"
	}
}

func ringStatus(state policy.State) []v1alpha1.RingStatus {
	out := make([]v1alpha1.RingStatus, len(state.Rings))
	for i, ring := range state.Rings {
		out[i] = v1alpha1.RingStatus{
			Name:      ring.Name,
			Version:   ring.Version,
			Phase:     ring.Phase,
			Since:     metaTime(ring.Since),
			Endpoints: append([]string{}, ring.Endpoints...),
		}
	}
	return out
}

func endpointStatus(state policy.State) []v1alpha1.EndpointInventory {
	out := make([]v1alpha1.EndpointInventory, len(state.Members))
	for i, member := range state.Members {
		out[i] = v1alpha1.EndpointInventory{
			ID:              member.ID,
			Hostname:        member.Hostname,
			Version:         member.Version,
			Release:         member.Release,
			Since:           metaTime(member.Since),
			PreviousVersion: member.PreviousVersion,
			PreviousRelease: member.PreviousRelease,
			Ring:            member.Ring,
			LastHeartbeat:   metaTime(member.LastHeartbeat),
		}
	}
	return out
}

func abandonedStatus(state policy.State) []v1alpha1.AbandonedRollout {
	out := make([]v1alpha1.AbandonedRollout, len(state.Abandoned))
	for i, abandoned := range state.Abandoned {
		out[i] = v1alpha1.AbandonedRollout{
			Version: abandoned.Version,
			Release: abandoned.Release,
			Ring:    abandoned.Ring,
			At:      metav1.NewTime(abandoned.At),
			Reason:  abandoned.Reason,
		}
	}
	return out
}

func statusToState(st v1alpha1.AgentFleetStatus) policy.State {
	state := policy.State{
		TargetVersion: st.TargetVersion,
		Release:       st.Release,
		Phase:         st.Phase,
		Reason:        st.Reason,
		Confirmed:     st.ConfirmedRings,
		Holding:       st.Holding,
		HoldIndex:     st.HoldIndex,
	}
	if st.HoldUntil != nil {
		state.HoldUntil = st.HoldUntil.Time
	}
	for _, ring := range st.Rings {
		view := policy.RingView{
			Name:      ring.Name,
			Version:   ring.Version,
			Phase:     ring.Phase,
			Endpoints: append([]string{}, ring.Endpoints...),
		}
		if ring.Since != nil {
			view.Since = ring.Since.Time
		}
		state.Rings = append(state.Rings, view)
	}
	for _, abandoned := range st.Abandoned {
		state.Abandoned = append(state.Abandoned, policy.Abandoned{
			Version: abandoned.Version,
			Release: abandoned.Release,
			Ring:    abandoned.Ring,
			At:      abandoned.At.Time,
			Reason:  abandoned.Reason,
		})
	}
	return state
}
