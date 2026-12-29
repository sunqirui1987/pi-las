-- 仅在官方 PostgreSQL 镜像首次初始化空卷时执行。业务表全部由 Go 迁移命令管理。
\set ON_ERROR_STOP on
\set app_password `cat /run/secrets/app_password`
CREATE ROLE pilas LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE PASSWORD :'app_password';
CREATE DATABASE pilas OWNER pilas;
