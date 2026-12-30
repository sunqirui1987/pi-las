// Package config 加载进程配置，不记录配置值或打开数据库。
package config

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/url"
	"strings"
)

// Config 是网关启动所需的连接、监听与并发配置。
type Config struct {
	DatabaseURL      string
	ListenAddress    string
	ConsoleOrigin    string
	AdminSetupDigest string
	TaskConcurrency  int
}

// Load 校验 HTTP 监听地址、控制台原点和授权配置，缺失时启动失败。
func Load(path string) (Config, error) {
	file, err := loadFile(path)
	if err != nil {
		return Config{}, err
	}
	address := strings.TrimSpace(file.ListenAddress)
	if address == "" {
		address = "127.0.0.1:8080"
	}
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return Config{}, errors.New("listen_address 不是有效监听地址")
	}
	var origin string
	if file.ConsoleOrigin != nil {
		origin = strings.TrimSpace(*file.ConsoleOrigin)
	} else if net.ParseIP(host).IsLoopback() {
		origin = "http://127.0.0.1:3000"
	}
	if origin != "same-origin" && !validOrigin(origin) {
		return Config{}, errors.New("console_origin 必须是 same-origin、HTTPS 原点，或本地回环 HTTP 原点，不含路径或参数")
	}
	if file.AdminSetupDigest != "" {
		digest, err := hex.DecodeString(file.AdminSetupDigest)
		if err != nil || len(digest) != sha256.Size || origin != "same-origin" || file.Admin != (adminSettings{}) {
			return Config{}, errors.New("管理员设置码摘要必须是 32 字节十六进制值，仅限 HTTPS 同源模式且不能预设账号")
		}
	}
	concurrency, err := file.TaskQueue.concurrency()
	if err != nil {
		return Config{}, err
	}
	return Config{
		TaskConcurrency:  concurrency,
		DatabaseURL:      file.DatabaseURL,
		ListenAddress:    address,
		ConsoleOrigin:    origin,
		AdminSetupDigest: strings.ToLower(file.AdminSetupDigest),
	}, nil
}

// validOrigin 拒绝账号、路径、查询和片段，只允许配置 HTTPS 或回环 HTTP 地址。
func validOrigin(value string) bool {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil {
		return false
	}
	if value != parsed.Scheme+"://"+parsed.Host {
		return false
	}
	host := parsed.Hostname()
	return parsed.Scheme == "https" ||
		(parsed.Scheme == "http" && (host == "localhost" || net.ParseIP(host).IsLoopback()))
}
