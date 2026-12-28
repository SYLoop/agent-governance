#!/usr/bin/env bash
# Job setup that GitHub Actions gets from the runner image or from
# actions/setup-go, actions/setup-node, and the hosted Docker daemon.
# The product commands run after this script. It does not print secrets.
set -euo pipefail

usage() {
	echo "usage: prelude.sh postgres-loopback|node|golangci-lint|docker|gh|apt <packages>" >&2
	exit 2
}

if [[ $# -lt 1 ]]; then
	usage
fi

export DEBIAN_FRONTEND=noninteractive

apt_install() {
	apt-get update
	apt-get install -y --no-install-recommends "$@"
}

need_amd64() {
	local arch
	arch=$(uname -m)
	if [[ "$arch" != "x86_64" ]]; then
		echo "linux/amd64 is required (GitHub ubuntu-latest). This runner is ${arch}." >&2
		exit 1
	fi
}

cmd=$1
shift

case "$cmd" in
postgres-loopback)
	if ! command -v pg_isready >/dev/null 2>&1 || ! command -v socat >/dev/null 2>&1; then
		apt_install postgresql-client socat
	fi
	user=${POSTGRES_USER:-governance}
	db=${POSTGRES_DB:-governance}
	ready=0
	for _ in $(seq 1 30); do
		if pg_isready -h postgres -U "$user" -d "$db"; then
			ready=1
			break
		fi
		sleep 2
	done
	if [[ "$ready" != 1 ]]; then
		echo "postgres service did not become ready" >&2
		exit 1
	fi
	# GitHub publishes the service on the job's loopback. GitLab's service
	# hostname is the alias. Force localhost to 127.0.0.1 and forward that
	# port to the service so the database URL can stay identical.
	if [[ -f /etc/hosts ]]; then
		grep -v 'localhost' /etc/hosts >/tmp/hosts.no-localhost || true
		printf '127.0.0.1 localhost\n' >>/tmp/hosts.no-localhost
		cat /tmp/hosts.no-localhost >/etc/hosts
	fi
	if ! pg_isready -h 127.0.0.1 -p 5432 -U "$user" -d "$db" >/dev/null 2>&1; then
		nohup socat TCP-LISTEN:5432,fork,reuseaddr,bind=127.0.0.1 TCP:postgres:5432 >/tmp/socat-postgres.log 2>&1 &
		disown || true
	fi
	ready=0
	for _ in $(seq 1 20); do
		if pg_isready -h localhost -U "$user" -d "$db"; then
			ready=1
			break
		fi
		sleep 0.5
	done
	if [[ "$ready" != 1 ]]; then
		echo "localhost:5432 did not reach the postgres service" >&2
		cat /tmp/socat-postgres.log >&2 || true
		exit 1
	fi
	;;
node)
	need_amd64
	if command -v node >/dev/null 2>&1; then
		have=$(node -v || true)
		if [[ "$have" == v22.* ]]; then
			echo "node ${have}"
			exit 0
		fi
	fi
	if ! command -v xz >/dev/null 2>&1; then
		apt_install xz-utils
	fi
	ver=v22.23.5
	sum=cdeb8670a0c81f51b4dc4ac61919f9b1ad917b304bf8221eb939570663d240f8
	tmp=$(mktemp -d)
	trap 'rm -rf "$tmp"' EXIT
	curl -fsSL -o "$tmp/node.tar.xz" "https://nodejs.org/dist/${ver}/node-${ver}-linux-x64.tar.xz"
	echo "${sum}  $tmp/node.tar.xz" | sha256sum -c -
	tar -xJf "$tmp/node.tar.xz" -C /usr/local --strip-components=1
	node -v
	npm -v
	;;
golangci-lint)
	need_amd64
	if command -v golangci-lint >/dev/null 2>&1 && golangci-lint version 2>/dev/null | grep -q '2\.15\.0'; then
		golangci-lint version
		exit 0
	fi
	sum=9b7fe6a6bf6334b98decf8d86b11415ea7889afdabdd1959fdce23af2a9ebcea
	tmp=$(mktemp -d)
	trap 'rm -rf "$tmp"' EXIT
	archive=golangci-lint-2.15.0-linux-amd64.tar.gz
	curl -fsSL -o "$tmp/$archive" "https://github.com/golangci/golangci-lint/releases/download/v2.15.0/${archive}"
	echo "${sum}  $tmp/$archive" | sha256sum -c -
	tar -xzf "$tmp/$archive" -C "$tmp"
	install -m 0755 "$tmp/golangci-lint-2.15.0-linux-amd64/golangci-lint" /usr/local/bin/golangci-lint
	golangci-lint version
	;;
docker)
	if ! command -v python3 >/dev/null 2>&1 || ! command -v curl >/dev/null 2>&1 || ! command -v openssl >/dev/null 2>&1; then
		apt_install python3 ca-certificates curl openssl
	fi
	# A shell executor is a VM, like a GitHub-hosted runner. Docker publishes
	# onto the job's loopback. GitLab.com shared runners are containers
	# (/.dockerenv). A mounted host socket would publish onto the host, not
	# onto this container's 127.0.0.1, so those jobs start dockerd here.
	if [[ ! -f /.dockerenv ]] && docker info >/dev/null 2>&1; then
		echo "using the host docker daemon"
		docker compose version
		exit 0
	fi
	if [[ "${GITLAB_USE_HOST_DOCKER:-}" == 1 ]]; then
		echo "GITLAB_USE_HOST_DOCKER=1"
		docker info
		docker compose version
		exit 0
	fi
	if ! command -v dockerd >/dev/null 2>&1 || ! docker compose version >/dev/null 2>&1; then
		apt_install ca-certificates curl
		install -m 0755 -d /etc/apt/keyrings
		curl -fsSL https://download.docker.com/linux/debian/gpg -o /etc/apt/keyrings/docker.asc
		chmod a+r /etc/apt/keyrings/docker.asc
		# shellcheck disable=SC1091
		. /etc/os-release
		if [[ -z "${VERSION_CODENAME:-}" ]]; then
			echo "os-release has no VERSION_CODENAME" >&2
			exit 1
		fi
		arch=$(dpkg --print-architecture)
		printf 'deb [arch=%s signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/debian %s stable\n' "$arch" "$VERSION_CODENAME" >/etc/apt/sources.list.d/docker.list
		apt-get update
		apt-get install -y --no-install-recommends docker-ce docker-ce-cli containerd.io docker-compose-plugin iptables
	fi
	if [[ -S /var/run/docker.sock ]]; then
		mv /var/run/docker.sock /var/run/docker.sock.host
	fi
	unset DOCKER_HOST || true
	if [[ -f /sys/fs/cgroup/cgroup.controllers ]]; then
		mkdir -p /sys/fs/cgroup/init
		if [[ -f /sys/fs/cgroup/cgroup.procs ]]; then
			while read -r proc; do
				echo "$proc" >/sys/fs/cgroup/init/cgroup.procs 2>/dev/null || true
			done </sys/fs/cgroup/cgroup.procs || true
		fi
		sed -e 's/ / +/g' -e 's/^/+/' </sys/fs/cgroup/cgroup.controllers >/sys/fs/cgroup/cgroup.subtree_control || true
	fi
	mkdir -p /var/log
	nohup dockerd --host=unix:///var/run/docker.sock >/var/log/dockerd.log 2>&1 &
	disown || true
	ready=0
	for _ in $(seq 1 60); do
		if docker info >/dev/null 2>&1; then
			ready=1
			break
		fi
		sleep 1
	done
	if [[ "$ready" != 1 ]]; then
		echo "dockerd did not start. GitLab.com shared runners are privileged, which an in-job daemon needs. A shell runner with host Docker should not enter this branch. The log follows." >&2
		cat /var/log/dockerd.log >&2 || true
		exit 1
	fi
	docker compose version
	;;
gh)
	if command -v gh >/dev/null 2>&1; then
		gh --version
		exit 0
	fi
	apt_install ca-certificates curl
	install -m 0755 -d /etc/apt/keyrings
	curl -fsSL https://cli.github.com/packages/githubcli-archive-keyring.gpg -o /etc/apt/keyrings/githubcli-archive-keyring.gpg
	chmod a+r /etc/apt/keyrings/githubcli-archive-keyring.gpg
	arch=$(dpkg --print-architecture)
	printf 'deb [arch=%s signed-by=/etc/apt/keyrings/githubcli-archive-keyring.gpg] https://cli.github.com/packages stable main\n' "$arch" >/etc/apt/sources.list.d/github-cli.list
	apt-get update
	apt-get install -y gh
	gh --version
	;;
apt)
	if [[ $# -lt 1 ]]; then
		usage
	fi
	apt_install "$@"
	;;
*)
	usage
	;;
esac
