#!/usr/bin/env bash
# 在临时目录验证发行包生成的管理命令。使用合成密钥，不访问 Docker 或真实实例。
set -euo pipefail

cd "$(dirname "$0")/../.."
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
python3 -m deploy.docker.package sunqirui1987/pi-las v1.0.0 > "$work/install.sh"
cd "$work"
bash install.sh --install-only
bash -n pi-las/bin/pi-las
# 实例命令拒绝旧命令、数字和多余参数。
diff -u <(printf '%s\n' info start restart stop upgrade passwd env testdata demo cleandata) <(pi-las/bin/pi-las | awk '/^  pi-las / { print $2 }')
for action in 2 admin init-admin test_data backup purge run; do
    if pi-las/bin/pi-las "$action" >/dev/null 2>&1; then
        echo '实例接受了已删除的命令。' >&2
        exit 1
    fi
done
# 使用伪终端核对实际生成的命令，Docker 和文件锁均使用替身。
mkdir fake
export PATH="$work/fake:$PATH"
printf '#!/bin/sh\nexit 0\n' > fake/flock
cat > fake/docker <<'EOF'
#!/usr/bin/env bash
set -eu
echo "$*" >> docker.log
[[ $* == 'compose run --rm --no-deps admin cleandata --installed' ]] || exit 9
exit "${CLEAR_STATUS:-0}"
EOF
chmod +x fake/flock fake/docker
python3 - <<'PY'
import os
import pty
import subprocess
from pathlib import Path

os.chdir("pi-las")
project = next(x.split("=", 1)[1] for x in Path(".env").read_text().splitlines()
               if x.startswith("COMPOSE_PROJECT_NAME="))
config = Path("initial/config.yaml")
config.write_text("fixture")
log = Path("docker.log")

def confirm(text, status=0):
    master, slave = pty.openpty()
    try:
        os.write(master, (text + "\n").encode())
        return subprocess.run(["bin/pi-las", "cleandata"], stdin=slave, timeout=10,
                              env=dict(os.environ, CLEAR_STATUS=str(status))).returncode
    finally:
        os.close(master)
        os.close(slave)

assert subprocess.run(["bin/pi-las", "cleandata"], input=(project + "\n").encode()).returncode
assert subprocess.run(["bin/pi-las", "cleandata", "--force"]).returncode
assert not log.exists() and config.exists()
assert confirm("cleandata", 1) != 0
assert confirm("cleandata") == 0
assert log.read_text().splitlines() == ["compose run --rm --no-deps admin cleandata --installed"] * 2
assert config.read_text() == "fixture"
PY
# 安装器与实例升级共用密钥校验。
source <(sed -n '/^verify_gateway_keys() {/,/^}/p' install.sh)
mkdir keys
touch keys/.volume keys/keys.ready
for name in kodo model-connection las-connection; do
    head -c 32 /dev/zero > "keys/$name.key"
done

# check_archive 对照升级前后的令牌表，确保部分丢失的归档不能通过校验。
check_archive() {
    local schema=$1 expected=$2 actual=reject
    tar -cf keys.tar -C keys .
    if verify_gateway_keys keys.tar "$schema"; then
        actual=accept
    fi
    if [[ $actual != "$expected" ]]; then
        echo "归档校验与预期不符，预期 $expected，实际 $actual" >&2
        exit 1
    fi
}

previous='CREATE TABLE public.pilas_client_tokens (digest character(64) NOT NULL);'
current='CREATE TABLE public.pilas_client_tokens (digest character(64) NOT NULL, secret_cipher bytea);'
check_archive "$previous" accept
check_archive "$current" reject
touch keys/client-token.ready
check_archive "$current" reject
head -c 32 /dev/zero > keys/client-token.key
check_archive "$current" accept
check_archive "" reject
rm keys/client-token.ready
check_archive "$current" reject
check_archive "$previous" reject
touch keys/client-token.ready
head -c 31 /dev/zero > keys/client-token.key
check_archive "$current" reject
head -c 32 /dev/zero > keys/client-token.key
rm keys/keys.ready
check_archive "$current" reject
touch keys/keys.ready
rm keys/.volume
check_archive "$current" reject
touch keys/.volume
check_archive "$current" accept
echo '升级前后密钥归档校验通过。'

# 从实例外调用命令，模拟版本查询、公开文件下载与容器操作。
export FIXTURE="$work" REVISION=0123456789abcdef0123456789abcdef01234567
ln -s "$work/pi-las/bin/pi-las" fake/pi-las
cat > fake/wget <<'EOF'
#!/usr/bin/env bash
set -eu
if [[ ${RATE_LIMIT:-} == yes ]]; then
    printf '  HTTP/1.1 403 Forbidden\n  X-RateLimit-Remaining: 0\n  X-RateLimit-Reset: 1798899803\n' >&2
    exit 8
fi
case ${!#} in
    */actions/workflows/docker.yml/runs*) echo "{\"head_sha\":\"$REVISION\"}" ;;
    */commits/main) echo "$REVISION" ;;
    */compare/v1.0.0..."$REVISION"*) echo "{\"status\":\"${RELATION:-ahead}\"}" ;;
    */"$REVISION"/deploy/docker/*)
        while [[ $1 != -O ]]; do shift; done
        echo "new $2" > "$2" ;;
    *) exit 9 ;;
esac
EOF
cat > fake/docker <<'EOF'
#!/usr/bin/env bash
set -eu
echo "$*" >> "$FIXTURE/upgrade.log"
case $* in
    'compose version') echo 'Docker Compose version v2.30.0' ;;
    'info --format '*) echo linux/amd64 ;;
    'compose config --quiet'|'compose stop web api') ;;
    'compose pull postgres api web') exit "${PULL_STATUS:-0}" ;;
    'compose exec -T postgres pg_dump '*) echo dump ;;
    'compose exec -T postgres pg_restore '*) echo 'CREATE TABLE public.pilas_client_tokens (secret_cipher bytea);' ;;
    'compose run --rm --no-deps -T --entrypoint tar '*) cat "$FIXTURE/keys.tar" ;;
    'compose run --rm --no-deps -T migrate '*) exit "${MIGRATE_STATUS:-0}" ;;
    'compose up -d --wait '*) ;;
    *) exit 9 ;;
esac
EOF
chmod +x fake/wget
echo 'PILAS_PORT=15000' >> pi-las/.env
cp pi-las/.env original.env
if pi-las upgrade --force >/dev/null 2>&1 || RELATION=diverged pi-las upgrade; then
    echo '不应接受多余参数或分叉版本。' >&2
    exit 1
fi
if TZ=UTC RATE_LIMIT=yes pi-las upgrade > limited.log 2>&1; then
    echo '请求限流时应中止升级。' >&2
    exit 1
fi
grep -q '额度已用完.*2027-01-02 14:23:23' limited.log
RELATION=behind pi-las upgrade
if PULL_STATUS=1 pi-las upgrade; then
    echo '镜像拉取失败应中止升级。' >&2
    exit 1
fi
test "$(grep -c '^compose stop ' upgrade.log)" -eq 0
if MIGRATE_STATUS=1 pi-las upgrade; then
    echo '迁移失败应返回非零状态。' >&2
    exit 1
fi
cmp original.env pi-las/.env
grep -q '^compose run .* migrate migrate ' upgrade.log
grep -q '^compose up ' upgrade.log
pi-las upgrade
sed "s/^PILAS_TAG=.*/PILAS_TAG=sha-$REVISION/" original.env | diff -u - pi-las/.env
test -n "$(find pi-las/.env -perm 600)"
grep -qx fixture pi-las/initial/config.yaml
pi-las upgrade
test "$(grep -c '^compose stop ' upgrade.log)" -eq 2
for backup in pi-las/backup.*; do
    cmp original.env "$backup/.env"
    cmp keys.tar "$backup/keys.tar"
    grep -qx dump "$backup/pilas.dump"
done
echo '实例升级与迁移失败恢复校验通过。'
