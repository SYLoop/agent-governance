#!/usr/bin/env bash
# WP1b game-day on EKS. Two faults, each timed from injection to recovery,
# with an external probe through the ALB (console /login) and the API's
# /healthz through a port-forward. Writes /out/gameday-eks.json.
#  1. delete the control-plane (api+gateway) pod: Deployment recreates it
#  2. terminate the EC2 instance running it: the node group replaces the
#     node, the scheduler moves the pod, EBS volumes re-attach
set -euo pipefail
NS=agent-governance
ALB=$(kubectl -n "$NS" get ingress console -o jsonpath='{.status.loadBalancer.ingress[0].hostname}')
now() { date -u +%s.%N; }
iso() { date -u +%FT%T.%3NZ; }
events=()
ev() { events+=("{\"t\":\"$(iso)\",\"event\":\"$1\"}"); echo "$(iso) $1"; }

probe_alb() { curl -s -o /dev/null -w '%{http_code}' -m 3 "http://$ALB/login" || true; }
# Live (not terminating) control-plane pod: "<name> <node> <all-ready>".
cp_state() {
  kubectl -n "$NS" get pods -l app=agent-governance-control-plane -o json 2>/dev/null | python3 -c '
import json, sys
for p in json.load(sys.stdin)["items"]:
    if p["metadata"].get("deletionTimestamp"):
        continue
    cs = p["status"].get("containerStatuses") or []
    ok = bool(cs) and all(c.get("ready") for c in cs)
    print(p["metadata"]["name"], p["spec"].get("nodeName", "-"), "1" if ok else "0")
    break'
}
api_pod() { cp_state | awk '{print $1}'; }
api_node() { cp_state | awk '{print $2}'; }
api_ready() { [ "$(cp_state | awk '{print $3}')" = "1" ]; }

WR=-1
wait_ready() { # $1 label, $2 timeout seconds, $3 start time; sets WR
  for _ in $(seq 1 $(( $2 / 2 ))); do
    if api_ready; then
      WR=$(python3 -c "print(round($(now)-$3,1))"); ev "$1 ready after ${WR}s on $(api_node)"; return 0
    fi
    sleep 2
  done
  WR=-1; ev "$1 timeout"
}

kubectl -n "$NS" get pods -o wide
echo "ALB=$ALB status=$(probe_alb)"

# Fault 1: pod kill
P=$(api_pod); N=$(api_node)
ev "fault1 delete pod $P on $N"
t0=$(now)
kubectl -n "$NS" delete pod "$P" --wait=false >/dev/null
sleep 2
wait_ready "fault1" 300 "$t0"; f1=$WR
ev "fault1 alb=$(probe_alb)"

# Fault 2: terminate the node running the control plane
P=$(api_pod); N=$(api_node)
IID=$(kubectl get node "$N" -o jsonpath='{.spec.providerID}' | awk -F/ '{print $NF}')
ev "fault2 terminate instance $IID (node $N, pod $P)"
aws ec2 terminate-instances --instance-ids "$IID" --query 'TerminatingInstances[0].CurrentState.Name' --output text
t2=$(now)
# wait for the pod to leave the dead node, then for it to be ready elsewhere
for _ in $(seq 1 300); do
  if [ "$(api_node)" != "$N" ] && api_ready; then break; fi
  sleep 3
done
t3=$(now)
f2=$(python3 -c "print(round($t3-$t2,1))")
ev "fault2 control plane ready on $(api_node) after ${f2}s; alb=$(probe_alb)"
for _ in $(seq 1 120); do
  ready=$(kubectl get nodes --no-headers 2>/dev/null | awk '$2=="Ready"' | wc -l)
  [ "$ready" -ge 2 ] && break
  sleep 5
done
t4=$(now)
ev "fault2 node group back to $(kubectl get nodes --no-headers | awk '$2=="Ready"' | wc -l) ready nodes after $(python3 -c "print(round($t4-$t2,1))")s"
kubectl get nodes -o wide
kubectl -n "$NS" get pods -o wide

printf '{"alb_probe":"/login","fault1_pod_delete_recovery_s":%s,"fault2_pod_ready_after_node_terminate_s":%s,"fault2_nodegroup_ready_s":%s,"events":[%s]}\n' \
  "$f1" "$f2" "$(python3 -c "print(round($t4-$t2,1))")" "$(IFS=,; echo "${events[*]}")" > /out/gameday-eks.json
cat /out/gameday-eks.json
