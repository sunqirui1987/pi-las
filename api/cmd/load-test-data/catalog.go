// 本文件维护固定采集目录与画布的对应关系，下载包不提供可执行定义。
package main

import (
	"context"
	_ "embed"
	"fmt"
	"io"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
	"github.com/sunqirui1987/pi-las/api/service/account"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/service/operator/builtin"
	"github.com/sunqirui1987/pi-las/api/service/workflow"
	"github.com/sunqirui1987/pi-las/api/service/worknode"
	"github.com/sunqirui1987/pi-las/api/storage"
	"github.com/sunqirui1987/pi-las/api/store"
)

//go:embed workflows.json
var sampleWorkflows string

// recordingSpec 描述同一任务的公开短片和完整录制。
type recordingSpec struct {
	key  string
	name string
	dir  string
}

// recordings 保持与发布清单一致的四项采集任务。
var recordings = []recordingSpec{
	{"d1", "蓝色方块入盒", "so101-d1v2-cube-pick-place"},
	{"d2", "翻开耳机盒", "so101-d2v1-case-open"},
	{"d3", "橙色笔入杯", "so101-d3v1-pen-cup"},
	{"d4", "推盒", "so101-d4v1-push-box"},
}

// sampleInput 固定一次示例运行需要选择的登记，附加输入键与画布编号一致。
type sampleInput struct {
	main  string
	extra []string
}

// sampleInputs 按内嵌文件顺序指定输入，追加任务使用完整录制，避免片段与原件重叠。
var sampleInputs = []sampleInput{
	{main: "d1"}, {main: "d2"}, {main: "d3"}, {main: "d4"},
	{main: "d1"}, {main: "d2"}, {main: "d3"}, {main: "d4"},
	{main: "d1-full", extra: []string{"d3"}},
	{main: "d2-full", extra: []string{"d4"}},
	{main: "d1-full", extra: []string{"d3", "d2", "d4"}},
}

// sampleCatalog 保存一次导入的装配，不拥有数据库连接，不启动后台任务。
type sampleCatalog struct {
	accounts *account.AccountService
	datasets *dataset.DatasetService
	database *store.Database
}

// install 复核算子登记、检查录制并导入完整画布。只显示可用输入，不触发计费调用。
func (c *sampleCatalog) install(ctx context.Context, root storage.Location, out io.Writer, bindings string) error {
	actor, err := auth.RequireMember(ctx)
	if err != nil {
		return err
	}
	definitions := builtin.Definitions()
	registry := store.NewOperatorRegistry(c.database)
	for _, def := range definitions {
		ok, err := registry.Exists(ctx, actor.WorkspaceID, def.ID)
		if err != nil {
			return err
		}
		if !ok {
			return domain.Problem("NOT_FOUND", "operator_id", "样例缺少已发布算子，请先运行迁移")
		}
	}
	nodes, err := worknode.NewService(nil, definitions)
	if err != nil {
		return err
	}
	flows := workflow.NewService(c.database.Session(ctx), nodes, nil)
	items, err := c.register(ctx, actor, root)
	if err != nil {
		return err
	}
	if _, err := c.accounts.ResolveWorkspace(ctx, actor.Subject, actor.WorkspaceID); err != nil {
		return err
	}
	details, err := flows.EnsureSamples(ctx, sampleWorkflows)
	if err != nil {
		return err
	}
	if len(details) != len(sampleInputs) {
		return domain.Problem("INVALID_SAMPLE", "workflows", "内嵌画布与输入清单数量不一致")
	}
	if bindings != "" {
		if err := writeBindings(bindings, details, items); err != nil {
			return err
		}
	}
	for i, flow := range details {
		selection := sampleInputs[i]
		fmt.Fprintf(out, "%s\n  主输入 %s\n", flow.Name, items[selection.main].Name)
		for _, key := range selection.extra {
			fmt.Fprintf(out, "  %s  %s\n", key, items[key+"-full"].Name)
		}
	}
	fmt.Fprintln(out, "8 个数据集和 11 条工作流已就绪。运行前请核对视频模型与 LAS 连接，导入未发起计费调用。")
	return nil
}

// register 逐个复核云端授权、格式和条数，事务内只写通过检查的登记，中断后复用已提交项。
func (c *sampleCatalog) register(ctx context.Context, actor auth.Identity, root storage.Location) (map[string]dataset.Dataset, error) {
	folder := storage.SampleFolder(root)
	existing := make(map[storage.Location]dataset.Dataset)
	query := dataset.CatalogQuery{Kind: "recording"}
	for {
		page, err := c.datasets.List(ctx, query)
		if err != nil {
			return nil, err
		}
		for _, item := range page.Items {
			if item.Source == dataset.SourceKodo && !item.IsResult && strings.HasPrefix(item.Location.Prefix, folder.Prefix) {
				existing[item.Location] = item
			}
		}
		if page.Next == "" {
			break
		}
		query.After = page.Next
	}
	items := make(map[string]dataset.Dataset)
	for _, spec := range recordings {
		for _, part := range []struct {
			key   string
			path  string
			label string
			count int
		}{
			{spec.key, "clips/" + spec.dir + "-clip/", "8 秒片段", 1},
			{spec.key + "-full", "episodes/" + spec.dir + "-full/", "8 条完整录制", 8},
		} {
			location := folder
			location.Prefix += part.path
			name := "SO-101 · " + spec.name + " · " + part.label
			item, err := c.ensureDataset(ctx, actor, existing[location], location, name, part.count)
			if err != nil {
				return nil, err
			}
			items[part.key] = item
			logging.FromContext(ctx).InfoContext(ctx, "test_data.dataset_ready", "dataset_id", item.ID, "episodes", part.count)
		}
	}
	return items, nil
}

// ensureDataset 复用同一授权位置的原始登记，禁止以同名的其他目录或结果副本替代输入。
func (c *sampleCatalog) ensureDataset(ctx context.Context, actor auth.Identity, item dataset.Dataset, location storage.Location, name string, count int) (dataset.Dataset, error) {
	prepared, report, err := c.datasets.PreparePartition(ctx, name, location)
	if err != nil {
		return dataset.Dataset{}, err
	}
	if report.Format != "LEROBOT_V3" || report.Episodes != count || report.Cameras != 2 {
		return dataset.Dataset{}, domain.Problem("INVALID_SAMPLE", "location", "录制格式、条数或双机位与已发布样例不一致")
	}
	if item.ID != "" {
		if item.Format != report.Format || item.Episodes == nil || *item.Episodes != count {
			return dataset.Dataset{}, domain.Problem("CONFLICT", "location", "已有登记与样例不符，请复核录制目录")
		}
		return item, nil
	}
	err = c.database.Transaction(ctx, func(tx context.Context) error {
		if _, err := c.accounts.ResolveWorkspace(tx, actor.Subject, actor.WorkspaceID); err != nil {
			return err
		}
		id, err := c.datasets.CommitImport(tx, prepared)
		if err != nil {
			return err
		}
		item = dataset.Dataset{ID: id, Name: name}
		return nil
	})
	if err != nil {
		return dataset.Dataset{}, err
	}
	return item, nil
}
