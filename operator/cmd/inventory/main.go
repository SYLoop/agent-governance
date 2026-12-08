package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/yansigit/agent-governance/operator/api/v1alpha1"
	"github.com/yansigit/agent-governance/operator/internal/inventory"
)

func main() {
	fs := flag.NewFlagSet("agent-fleet-inventory", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	kubeconfig := fs.String("kubeconfig", "", "path to a kubeconfig file")
	namespace := fs.String("namespace", "agent-fleet-system", "namespace to read")
	fleetName := fs.String("fleet", "", "AgentFleet name; empty lists every fleet in the namespace")
	if err := fs.Parse(os.Args[1:]); err != nil {
		os.Exit(2)
	}
	if err := run(*kubeconfig, *namespace, *fleetName); err != nil {
		fmt.Fprintf(os.Stderr, "inventory: %v\n", err)
		os.Exit(1)
	}
}

func run(kubeconfig, namespace, fleetName string) error {
	cfg, err := clientcmd.BuildConfigFromFlags("", kubeconfig)
	if err != nil {
		return err
	}
	if err := v1alpha1.AddToScheme(scheme.Scheme); err != nil {
		return err
	}
	c, err := client.New(cfg, client.Options{Scheme: scheme.Scheme})
	if err != nil {
		return err
	}
	ctx := context.Background()
	var fleets []v1alpha1.AgentFleet
	if fleetName != "" {
		fleet := &v1alpha1.AgentFleet{}
		if err := c.Get(ctx, client.ObjectKey{Namespace: namespace, Name: fleetName}, fleet); err != nil {
			return err
		}
		fleets = []v1alpha1.AgentFleet{*fleet}
	} else {
		list := &v1alpha1.AgentFleetList{}
		if err := c.List(ctx, list, client.InNamespace(namespace)); err != nil {
			return err
		}
		fleets = list.Items
	}
	for _, fleet := range fleets {
		fmt.Printf("# %s\n", fleet.Name)
		fmt.Print(inventory.Format(rows(fleet.Status.Endpoints)))
	}
	return nil
}

func rows(endpoints []v1alpha1.EndpointInventory) []inventory.Row {
	out := make([]inventory.Row, len(endpoints))
	for i, ep := range endpoints {
		out[i] = inventory.Row{ID: ep.ID, Hostname: ep.Hostname, Version: ep.Version, Release: ep.Release}
		if ep.Since != nil {
			out[i].Since = ep.Since.Time
		}
	}
	return out
}
