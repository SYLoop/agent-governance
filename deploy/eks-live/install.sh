#!/usr/bin/env bash
# WP1b live run: cluster add-ons + Agent Governance control plane on EKS.
# Run after `terragrunt run --all apply` in live/dev (TG_EKS_ENABLED=true),
# from a shell with AWS credentials, kubectl, helm and terragrunt.
# Env: AWS_REGION, OPERATOR_CIDR (the /32 allowed on the ALB),
# IMAGE_REGISTRY (<acct>.dkr.ecr.<region>.amazonaws.com/agent-governance), IMAGE_TAG.
# Secrets are read from Secrets Manager into a tmpfs and handed to kubectl
# as files. Nothing secret is printed or passed on argv.
set -euo pipefail

TG=/repo/deploy/terragrunt/live/dev
NS=agent-governance
PURPOSE=experience-build-2026-12-11
out() { (cd "$TG/$1" && terragrunt output -raw "$2" 2>/dev/null); }

CLUSTER=$(out eks cluster_name)
LBC_ROLE=$(out eks lb_controller_role_arn)
VPC_ID=$(out network vpc_id)
PG_HOST=$(out rds-postgres address)
MASTER_ARN=$(out rds-postgres master_secret_arn)
APP_ARN=$(out rds-postgres app_secret_arn)
REGION=${AWS_REGION}

aws eks update-kubeconfig --name "$CLUSTER" --region "$REGION" >/dev/null
kubectl get nodes -o wide

echo "== gp3 default StorageClass (volumes tagged purpose=$PURPOSE)"
kubectl apply -f - <<EOF
apiVersion: storage.k8s.io/v1
kind: StorageClass
metadata:
  name: gp3
  annotations:
    storageclass.kubernetes.io/is-default-class: "true"
provisioner: ebs.csi.aws.com
volumeBindingMode: WaitForFirstConsumer
reclaimPolicy: Delete
parameters:
  type: gp3
  encrypted: "true"
  tagSpecification_1: "purpose=$PURPOSE"
  tagSpecification_2: "Product=agent-governance"
EOF

echo "== AWS Load Balancer Controller (IRSA)"
helm repo add eks https://aws.github.io/eks-charts >/dev/null
helm repo update >/dev/null
helm upgrade --install aws-load-balancer-controller eks/aws-load-balancer-controller \
  -n kube-system --version 1.14.1 \
  --set clusterName="$CLUSTER" --set region="$REGION" --set vpcId="$VPC_ID" \
  --set serviceAccount.create=true --set serviceAccount.name=aws-load-balancer-controller \
  --set "serviceAccount.annotations.eks\.amazonaws\.com/role-arn=$LBC_ROLE" \
  --set "defaultTags.purpose=$PURPOSE" --set "defaultTags.Product=agent-governance" \
  --wait --timeout 5m
kubectl -n kube-system rollout status deploy/aws-load-balancer-controller --timeout=180s

echo "== namespace + database secret from Secrets Manager"
kubectl create namespace "$NS" --dry-run=client -o yaml | kubectl apply -f -
S=$(mktemp -d -p /dev/shm)
trap 'rm -rf "$S"' EXIT
aws secretsmanager get-secret-value --secret-id "$MASTER_ARN" --query SecretString --output text >"$S/master.json"
aws secretsmanager get-secret-value --secret-id "$APP_ARN" --query SecretString --output text >"$S/app.json"
python3 - "$S" "$PG_HOST" <<'PY'
import json, secrets, sys, urllib.parse as u
d, host = sys.argv[1], sys.argv[2]
m = json.load(open(f"{d}/master.json")); a = json.load(open(f"{d}/app.json"))
q = lambda s: u.quote(s, safe="")
open(f"{d}/postgres-password", "w").write(m["password"])
open(f"{d}/app-password", "w").write(a["password"])
open(f"{d}/redis-password", "w").write("")
open(f"{d}/grafana-password", "w").write(secrets.token_hex(24))
open(f"{d}/admin-dsn", "w").write(f"postgres://{m['username']}:{q(m['password'])}@{host}:5432/governance?sslmode=require")
open(f"{d}/app-dsn", "w").write(f"postgres://{a['username']}:{q(a['password'])}@{host}:5432/governance?sslmode=require")
PY
kubectl -n "$NS" create secret generic agent-governance-db \
  --from-file=admin-dsn="$S/admin-dsn" --from-file=app-dsn="$S/app-dsn" \
  --from-file=postgres-password="$S/postgres-password" --from-file=app-password="$S/app-password" \
  --from-file=redis-password="$S/redis-password" --from-file=grafana-password="$S/grafana-password" \
  --dry-run=client -o yaml | kubectl apply -f - >/dev/null
echo "secret agent-governance-db applied (keys only):"
kubectl -n "$NS" get secret agent-governance-db -o jsonpath='{.data}' | python3 -c 'import json,sys; print(sorted(json.load(sys.stdin)))'

echo "== governance_app role on RDS (same SQL as files/init.sh)"
kubectl -n "$NS" delete job pg-app-role --ignore-not-found >/dev/null
kubectl -n "$NS" apply -f - <<EOF
apiVersion: batch/v1
kind: Job
metadata:
  name: pg-app-role
spec:
  backoffLimit: 2
  ttlSecondsAfterFinished: 600
  template:
    spec:
      restartPolicy: Never
      containers:
        - name: psql
          image: postgres:16-alpine
          env:
            - name: PGPASSWORD
              valueFrom: {secretKeyRef: {name: agent-governance-db, key: postgres-password}}
            - name: APP_PASSWORD
              valueFrom: {secretKeyRef: {name: agent-governance-db, key: app-password}}
          command: ["sh", "-c"]
          args:
            - |
              set -eu
              psql "host=$PG_HOST port=5432 dbname=governance user=governance sslmode=require" -v ON_ERROR_STOP=1 -v app_password="\$APP_PASSWORD" <<'SQL'
              SELECT format('CREATE ROLE governance_app LOGIN PASSWORD %L NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE', :'app_password')
              WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'governance_app')
              \gexec
              SELECT format('ALTER ROLE governance_app WITH NOCREATEDB NOCREATEROLE LOGIN PASSWORD %L', :'app_password')
              \gexec
              -- RDS: the master is rds_superuser, not SUPERUSER, so it cannot
              -- name NOSUPERUSER/NOBYPASSRLS in ALTER ROLE. CREATE ROLE already
              -- defaults to both; assert instead of setting.
              SELECT 1 / (CASE WHEN EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'governance_app' AND (rolsuper OR rolbypassrls)) THEN 0 ELSE 1 END) AS assert_app_role_not_superuser;
              SELECT rolname, rolsuper, rolbypassrls FROM pg_roles WHERE rolname IN ('governance', 'governance_app') ORDER BY 1;
              SELECT version();
              SQL
EOF
kubectl -n "$NS" wait --for=condition=complete job/pg-app-role --timeout=180s
kubectl -n "$NS" logs job/pg-app-role

echo "== Helm install (values from the control-plane unit + image tag)"
(cd "$TG/control-plane" && terragrunt output -json helm_values) >/tmp/values.json
python3 - <<'PY'
import json, os
v = json.load(open("/tmp/values.json"))
v["image"]["tag"] = os.environ.get("IMAGE_TAG", "latest")
if os.environ.get("IMAGE_REGISTRY"):
    v["image"]["registry"] = os.environ["IMAGE_REGISTRY"]
v["image"]["pullPolicy"] = "IfNotPresent"
v["postgres"]["existingSecret"] = "agent-governance-db"
v.setdefault("console", {})["service"] = {"type": "ClusterIP", "port": 8080}
# The chart does not read these keys; keep them out of the release values.
for k in ("irsa", "messaging", "cluster"):
    v.pop(k, None)
json.dump(v, open("/tmp/values.json", "w"), indent=1)
print(json.dumps({k: v[k] for k in ("image", "postgres")}, indent=1))
PY
helm upgrade --install agent-governance /repo/deploy/helm/agent-governance -n "$NS" \
  -f /tmp/values.json --wait --timeout 10m
kubectl -n "$NS" get pods -o wide

echo "== console behind an internet-facing ALB, open only to the operator /32"
kubectl -n "$NS" apply -f - <<EOF
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: console
  annotations:
    alb.ingress.kubernetes.io/scheme: internet-facing
    alb.ingress.kubernetes.io/target-type: ip
    alb.ingress.kubernetes.io/inbound-cidrs: ${OPERATOR_CIDR}
    alb.ingress.kubernetes.io/healthcheck-path: /login
    alb.ingress.kubernetes.io/tags: purpose=${PURPOSE},Product=agent-governance
spec:
  ingressClassName: alb
  rules:
    - http:
        paths:
          - path: /
            pathType: Prefix
            backend:
              service:
                name: agent-governance-console
                port:
                  number: 8080
EOF
for _ in $(seq 1 60); do
  host=$(kubectl -n "$NS" get ingress console -o jsonpath='{.status.loadBalancer.ingress[0].hostname}' 2>/dev/null || true)
  [ -n "$host" ] && break
  sleep 10
done
echo "ALB: ${host:-<none>}"
