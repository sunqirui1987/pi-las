// 本文件管理网关的凭证加密材料，不读写数据库和 YAML。
package gateway

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const (
	kodoKeyFile            = "kodo.key"
	lasConnectionKeyFile   = "las-connection.key"
	modelConnectionKeyFile = "model-connection.key"
	credentialKeyBytes     = 32
)

// credentialKey 并发首启时只安装一把完整密钥；重启不会覆盖已存在的材料。
func credentialKey(configPath, keyFile string) ([]byte, error) {
	path, err := filepath.EvalSymlinks(configPath)
	if err != nil {
		return nil, errors.New("无法定位网关私有状态目录")
	}
	state := path + ".state"
	if err := os.Mkdir(state, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, errors.New("无法创建网关私有状态目录")
	}
	info, err := os.Lstat(state)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return nil, errors.New("网关状态目录必须是权限为 0700 的真实目录")
	}
	root, err := os.OpenRoot(state)
	if err != nil {
		return nil, errors.New("无法打开网关私有状态目录")
	}
	defer root.Close()
	dir, err := root.Open(".")
	if err != nil {
		return nil, errors.New("无法核对网关私有状态目录")
	}
	defer dir.Close()
	actual, err := dir.Stat()
	if err != nil || !os.SameFile(info, actual) || actual.Mode().Perm() != 0700 {
		return nil, errors.New("网关私有状态目录已变化")
	}
	if _, err := root.Lstat(keyFile); errors.Is(err, os.ErrNotExist) {
		if err := installCredentialKey(root, keyFile); err != nil {
			return nil, err
		}
	}
	if err := dir.Sync(); err != nil {
		return nil, errors.New("无法持久化网关密钥目录")
	}
	// 首启的目录项也须持久化，避免崩溃后丢失已用于加密入库的密钥。
	parent, err := os.Open(filepath.Dir(path))
	if err != nil {
		return nil, errors.New("无法打开网关状态的上级目录")
	}
	defer parent.Close()
	if err := parent.Sync(); err != nil {
		return nil, errors.New("无法持久化网关状态的上级目录")
	}
	return readCredentialKey(root, keyFile)
}

// installCredentialKey 写入和同步临时文件后，以不覆盖方式安装密钥。
func installCredentialKey(root *os.Root, keyFile string) error {
	var key [credentialKeyBytes]byte
	rand.Read(key[:])
	var suffix [16]byte
	rand.Read(suffix[:])
	name := ".new-" + hex.EncodeToString(suffix[:])
	file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fmt.Errorf("无法创建密钥文件 %s", keyFile)
	}
	defer root.Remove(name)
	_, writeErr := file.Write(key[:])
	syncErr := file.Sync()
	closeErr := file.Close()
	if errors.Join(writeErr, syncErr, closeErr) != nil {
		return fmt.Errorf("无法写入密钥文件 %s", keyFile)
	}
	if err := root.Link(name, keyFile); err != nil && !errors.Is(err, os.ErrExist) {
		return fmt.Errorf("无法安装密钥文件 %s", keyFile)
	}
	return nil
}

// readCredentialKey 拒绝损坏或非私有材料，避免静默覆盖导致已存凭证不可读。
func readCredentialKey(root *os.Root, keyFile string) ([]byte, error) {
	info, err := root.Lstat(keyFile)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() != credentialKeyBytes {
		return nil, fmt.Errorf("%s 必须是权限为 0600 的 32 字节普通文件", keyFile)
	}
	file, err := root.Open(keyFile)
	if err != nil {
		return nil, fmt.Errorf("无法打开密钥文件 %s", keyFile)
	}
	defer file.Close()
	actual, err := file.Stat()
	if err != nil || !os.SameFile(info, actual) || actual.Mode().Perm() != 0600 {
		return nil, fmt.Errorf("密钥文件 %s 已变化", keyFile)
	}
	key, err := io.ReadAll(io.LimitReader(file, credentialKeyBytes+1))
	if err != nil || len(key) != credentialKeyBytes {
		return nil, fmt.Errorf("无法读取密钥文件 %s", keyFile)
	}
	return key, nil
}
