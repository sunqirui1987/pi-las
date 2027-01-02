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
# 实例只提供八个日常操作，拒绝旧命令、数字和多余参数。
diff -u <(printf '%s\n' info start restart stop passwd env testdata demo) <(pi-las/bin/pi-las | awk '/^  pi-las / { print $2 }')
for action in 2 admin init-admin test_data upgrade backup purge run; do
    if pi-las/bin/pi-las "$action" >/dev/null 2>&1; then
        echo '实例接受了已删除的命令。' >&2
        exit 1
    fi
done
# 密钥校验仅由安装器的备份和升级流程执行。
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
echo '升级前后密钥归档校验通过。'
