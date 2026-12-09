package controller

// Package markers. controller-gen reads these as package comments and emits
// config/rbac/role.yaml. The namespace field makes a Role, not a ClusterRole.

// +kubebuilder:rbac:groups=fleet.agent-governance.dev,namespace=agent-fleet-system,resources=agentfleets,verbs=get;list;watch;update;patch
// +kubebuilder:rbac:groups=fleet.agent-governance.dev,namespace=agent-fleet-system,resources=agentfleets/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=fleet.agent-governance.dev,namespace=agent-fleet-system,resources=agentfleets/finalizers,verbs=update
// +kubebuilder:rbac:groups=fleet.agent-governance.dev,namespace=agent-fleet-system,resources=agentendpoints,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=fleet.agent-governance.dev,namespace=agent-fleet-system,resources=agentendpoints/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=apps,namespace=agent-fleet-system,resources=deployments,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups="",namespace=agent-fleet-system,resources=pods,verbs=get;list;watch
// +kubebuilder:rbac:groups=events.k8s.io,namespace=agent-fleet-system,resources=events,verbs=create;patch
