#!/bin/sh
# 离线准备数据库凭证和网关配置。持久卷不完整时停止，避免更换已有数据库的口令。
set -eu
umask 077

# 只允许安全的原点字符进入 YAML，完整原点规则仍由网关校验。
origin=${PILAS_ORIGIN:-http://127.0.0.1:$PILAS_PORT}
case "$origin" in
    *[!a-zA-Z0-9.:/-]*)
        echo "请检查 PILAS_ORIGIN 和 PILAS_PORT" >&2
        exit 1
        ;;
esac
# 只有空卷可以进入首次部署。初始化中断时沿用已生成的文件与原数据库。
if [ -f /config/initialized ]; then
    if [ ! -f "$PGDATA/PG_VERSION" ] || [ ! -f /credentials/ready ] ||
       [ ! -s /config/config.yaml ] || [ ! -f /keys/.volume ] ||
       [ -e /config/initializing ]; then
        echo "已有工作台缺少数据库、配置、凭证或密钥卷，请检查备份" >&2
        exit 1
    fi
elif [ ! -f /config/initializing ]; then
    if [ -e "$PGDATA/PG_VERSION" ] || [ -e /credentials/ready ] ||
       [ -e /config/config.yaml ] || [ -e /keys/.volume ]; then
        echo "已有持久化数据缺少初始化标记，请检查备份" >&2
        exit 1
    fi
    touch /config/initializing
    chown 10001:10001 /config/initializing
elif [ -f "$PGDATA/PG_VERSION" ] && {
    [ ! -f /credentials/ready ] || [ ! -s /config/config.yaml ] || [ ! -f /keys/.volume ]
}; then
    echo "首次初始化所需文件不完整，请检查备份" >&2
    exit 1
fi

# 首次生成两个独立随机口令，PostgreSQL 降权后仍需读取初始化文件。
if [ ! -f /credentials/ready ]; then
    for file in postgres_password app_password; do
        password=$(od -An -N24 -tx1 /dev/urandom | tr -d ' \n')
        test "${#password}" = 48
        printf '%s\n' "$password" > "/credentials/$file"
        chown postgres:postgres "/credentials/$file"
    done
    touch /credentials/ready
fi
test -s /credentials/postgres_password
password=$(cat /credentials/app_password)
test "${#password}" = 48

# 普通启动不重写配置。显式更改入口时只更新部署管理的原点，保留其他字段。
if [ -f /config/config.yaml ]; then
    if ! grep -Fxq "console_origin: \"$origin\"" /config/config.yaml; then
        grep -q '^console_origin:' /config/config.yaml
        sed "s|^console_origin:.*|console_origin: \"$origin\"|" /config/config.yaml > /config/config.tmp
        chown 10001:10001 /config/config.tmp
        mv /config/config.tmp /config/config.yaml
    fi
    exit 0
fi

# 网关只读配置，密钥目录由网关用户独占。原子替换避免中断留下半份 YAML。
mkdir -p /config/config.yaml.state
chown 10001:10001 /config /keys
chmod 700 /config /keys
# 首次迁移成功后，即使网关还没来得及生成密钥，也能辨认原来的卷。
touch /keys/.volume
chown 10001:10001 /keys/.volume
cat /config.example.yaml > /config/config.tmp
cat >> /config/config.tmp <<EOF_CONFIG
database_url: "postgres://pilas:$password@postgres:5432/pilas?sslmode=disable"
console_origin: "$origin"
EOF_CONFIG
chown 10001:10001 /config/config.tmp
mv /config/config.tmp /config/config.yaml
