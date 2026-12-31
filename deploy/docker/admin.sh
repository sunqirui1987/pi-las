#!/bin/sh
# 仅在一次性容器内收集首位管理员信息。临时 YAML 随容器的 tmpfs 一起销毁。
set -eu
umask 077
printf '管理员邮箱 / Email: '
IFS= read -r email
if [ -t 0 ]; then
    trap 'stty echo' EXIT
    trap 'exit 1' HUP INT TERM
    stty -echo
fi
printf '密码 / Password: '
IFS= read -r password
printf '\n确认密码 / Repeat password: '
IFS= read -r confirmation
printf '\n'
if [ -t 0 ]; then
    stty echo
    trap - EXIT HUP INT TERM
fi
if [ -z "$email" ]; then
    echo '请输入管理员邮箱 / Enter the administrator email.' >&2
    exit 1
fi
if ! printf '%s' "$password" | grep -q '[^[:space:]]'; then
    echo '密码不能为空或全为空白字符 / Enter a non-blank password.' >&2
    exit 1
fi
if [ "$password" != "$confirmation" ]; then
    echo '两次输入的密码不一致 / Passwords do not match.' >&2
    exit 1
fi

# 输入逐行读取，拒绝控制字符，用两个单引号转义 YAML 单引号。
if printf '%s' "$email$password" | LC_ALL=C grep -q '[[:cntrl:]]'; then
    echo '输入包含控制字符 / Invalid control character.' >&2
    exit 1
fi
{
    cat /config/config.yaml
    printf "admin:\n  name: Admin\n  email: '%s'\n  password: '%s'\n" \
        "$(printf '%s' "$email" | sed "s/'/''/g")" \
        "$(printf '%s' "$password" | sed "s/'/''/g")"
} > /tmp/admin.yaml
# 成功时只显示登录提示，失败时保留迁移编号和诊断信息。
if ! migrate -admin-only -config /tmp/admin.yaml 2>/tmp/migrate.log; then
    cat /tmp/migrate.log >&2
    echo '请检查邮箱、密码要求及上方错误信息。 / Check the error, email and password requirements.' >&2
    exit 1
fi
echo '管理员已就绪，已有账号和密码保持不变。 / Administrator ready. Existing credentials are unchanged.'
