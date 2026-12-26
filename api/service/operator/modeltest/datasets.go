// 本文件提供管理员测试数据源，区分共享录制和本人验证通过的隔离结果。
package modeltest

import (
	"context"
	"errors"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/model/entity"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
)

// Sources 只投影具名管理员可用于独立测试的共享数据及本人已验证结果。
func (s *Service) Sources(ctx context.Context) ([]dataset.TestSource, error) {
	identity, err := Identity(ctx)
	if err != nil {
		return nil, err
	}
	items, err := s.data.Sources(ctx)
	if err != nil {
		return nil, err
	}
	runs, err := s.repository.Results(ctx, identity, "")
	if err != nil {
		return nil, err
	}
	for _, run := range runs {
		result, err := readResult(run)
		if err != nil {
			return nil, err
		}
		if err := s.data.CanReadResult(ctx, identity.ProjectID, result); err != nil {
			var problem *domain.Error
			if errors.As(err, &problem) && problem.Code == "NO_ALLOWED_ROUTE" {
				continue
			}
			return nil, err
		}
		items = append(items, dataset.TestSource{ID: run.ID, Name: "测试结果 · " + run.ID, Test: true})
	}
	return items, nil
}

// Preview 只按登记 ID 或经范围校验的成功测试回执查看摘要。
func (s *Service) Preview(ctx context.Context, id string) (dataset.Preview, error) {
	identity, err := Identity(ctx)
	if err != nil {
		return dataset.Preview{}, err
	}
	result, err := s.source(ctx, identity, id)
	if err != nil {
		return dataset.Preview{}, err
	}
	return s.data.Preview(ctx, id, result)
}

// source 将隔离 ID 解析为已发布且属于同一管理员的修订，不回退到普通授权。
func (s *Service) source(ctx context.Context, identity auth.Identity, id string) (*dataset.TestRevision, error) {
	if !strings.HasPrefix(id, "mt_") {
		return nil, nil
	}
	runs, err := s.repository.Results(ctx, identity, id)
	if err != nil {
		return nil, err
	}
	if len(runs) != 1 {
		return nil, domain.Problem("NOT_FOUND", "dataset_id", "没有可读取的隔离测试结果")
	}
	result, err := readResult(runs[0])
	return &result, err
}

// selectionFor 只从已受理的记录恢复样本和确认过的相机。
func selectionFor(run entity.ModelTestRun) dataset.EvidenceSelection {
	return dataset.EvidenceSelection{
		DatasetID: run.DatasetID,
		SampleID:  run.SampleID,
		Revision:  run.InputRevision,
		Camera:    run.CameraKey,
	}
}
