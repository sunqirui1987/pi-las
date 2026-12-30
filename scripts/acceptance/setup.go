// 本文件只通过管理接口补建缺失连接，指定录制须通过当前工作台预检。
package acceptance

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/admin"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/storage"
)

// connectionState 忽略配置接口回填的密钥。
type connectionState struct {
	Configured bool   `json:"configured"`
	Default    string `json:"default_model"`
}

// connections 先核对缺失项，已有模型无默认值时只在本轮指定模型。
func (s *suite) connections(ctx context.Context) error {
	const modelPath = "admin/model-connection"
	const lasPath = "admin/las-connection"
	var model, lake connectionState
	if err := s.request(ctx, "GET", modelPath, nil, &model, 200); err != nil {
		return fmt.Errorf("查询模型配置 %w", err)
	}
	if err := s.request(ctx, "GET", lasPath, nil, &lake, 200); err != nil {
		return fmt.Errorf("查询火山配置 %w", err)
	}
	if model.Default != "" {
		s.cfg.Model.Default = model.Default
	}
	if s.cfg.Model.Default == "" {
		return errors.New("请填写 model.default_model")
	}
	if !model.Configured && (s.cfg.Model.BaseURL == "" || s.cfg.Model.Key == "") {
		return errors.New("缺少模型连接，请填写 model.base_url 和 model.api_key")
	}
	if !lake.Configured && s.cfg.LASKey == "" {
		return errors.New("缺少火山连接，请填写 las_default_api_key")
	}
	if !model.Configured {
		if err := s.request(ctx, "PUT", modelPath, s.cfg.Model, &model, 200); err != nil {
			return fmt.Errorf("保存模型配置 %w", err)
		}
		fmt.Fprintln(s.log, "新增模型连接")
	}
	if !lake.Configured {
		keys := struct {
			Key string `json:"las_default_api_key"`
		}{Key: s.cfg.LASKey}
		if err := s.request(ctx, "PUT", lasPath, keys, &lake, 200); err != nil {
			return fmt.Errorf("保存火山配置 %w", err)
		}
		fmt.Fprintln(s.log, "新增火山 LAS 连接")
	}
	if !model.Configured || !lake.Configured {
		return errors.New("模型或火山连接未就绪")
	}
	return nil
}

// grant 对录制选择覆盖该目录的最具体授权，结果写入必须精确命中指定根。
func (s *suite) grant(ctx context.Context, b Bucket, purpose storage.Purpose) (storage.Location, error) {
	const path = "admin/storage"
	var target storage.Location
	for attempt := 0; attempt < 2; attempt++ {
		var grants []admin.Grant
		if err := s.request(ctx, "GET", path, nil, &grants, 200); err != nil {
			return target, err
		}
		var match admin.Grant
		for _, g := range grants {
			if g.Purpose != purpose || g.Bucket != b.Bucket {
				continue
			}
			if g.Prefix != b.Prefix && (purpose != storage.Recording || !strings.HasPrefix(b.Prefix, g.Prefix)) {
				continue
			}
			if len(g.Prefix) > len(match.Prefix) {
				match = g
			}
		}
		if match.Disabled {
			return target, errors.New("指定存储已停用，请核对授权")
		}
		if match.ID != "" {
			target = storage.Location{ConnectionID: match.ID, Bucket: b.Bucket, Prefix: b.Prefix}
			if !target.Valid() {
				return target, errors.New("请检查目录前缀及末尾斜杠")
			}
			return target, nil
		}
		if attempt != 0 {
			break
		}
		if b.Access == "" || b.Secret == "" || (b.Endpoint == "" && b.Domain == "") {
			return target, fmt.Errorf("缺少 %s 授权，请填写七牛地址和密钥对", purpose)
		}
		input := admin.GrantInput{
			Bucket:         b.Bucket,
			Prefix:         b.Prefix,
			Purpose:        purpose,
			DownloadDomain: b.Domain,
			S3Endpoint:     b.Endpoint,
			AccessKey:      b.Access,
			SecretKey:      b.Secret,
		}
		if err := s.request(ctx, "POST", path, input, nil, 204); err != nil {
			return target, fmt.Errorf("新增七牛 %s 授权 %w", purpose, err)
		}
		fmt.Fprintln(s.log, "新增七牛授权", purpose)
	}
	return target, errors.New("无法确认新增的存储授权")
}

// recording 复用指定的源登记，或在校验当前目录修订后登记一次。
func (s *suite) recording(ctx context.Context) (string, error) {
	if id := s.cfg.DatasetID; id != "" {
		var source dataset.Dataset
		if err := s.request(ctx, "GET", "datasets/"+id, nil, &source, 200); err != nil {
			return "", err
		}
		if source.ID != id || source.IsResult || !source.Location.Valid() {
			return "", errors.New("请指定已绑定的源录制")
		}
		return id, nil
	}
	loc, err := s.grant(ctx, s.cfg.Recording, storage.Recording)
	if err != nil {
		return "", err
	}
	var list struct {
		Items []dataset.Dataset `json:"items"`
	}
	if err := s.request(ctx, "GET", "datasets", nil, &list, 200); err != nil {
		return "", err
	}
	for _, item := range list.Items {
		if item.Location == loc && !item.IsResult {
			return item.ID, nil
		}
	}
	form := struct {
		Location storage.Location `json:"location"`
	}{Location: loc}
	var check dataset.DirectoryCheck
	if err := s.request(ctx, "POST", "datasets/directory-check", form, &check, 200); err != nil {
		return "", fmt.Errorf("预检录制 %w", err)
	}
	if check.Revision == "" || check.Episodes < 1 {
		return "", errors.New("无法确认非空录制及其修订")
	}
	input := dataset.DirectoryImport{
		Name:     domain.ID("验收录制-"),
		Location: &loc,
		Revision: check.Revision,
	}
	var registered dataset.Dataset
	if err := s.request(ctx, "POST", "datasets", input, &registered, 201); err != nil {
		return "", fmt.Errorf("登记录制 %w", err)
	}
	return registered.ID, nil
}
