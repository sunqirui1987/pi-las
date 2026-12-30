// 本文件通过七牛 UC 的空间查询获取主区域的首选路由，不保存查询缓存或凭证。
package kodo

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/logging"
)

const regionURL = "https://uc.qiniuapi.com/v4/query"

// RegionRoutes 是空间主区域的原生管理与上传路由；下载地址由管理员独立配置。
type RegionRoutes struct {
	List, Stat, Upload string
}

// RegionResolver 只访问七牛固定查询地址，失败不切换到猜测区域。
type RegionResolver struct{ http *http.Client }

// NewRegionResolver 构造有界且禁止重定向的区域查询客户端。
func NewRegionResolver() *RegionResolver {
	return &RegionResolver{http: &http.Client{Timeout: 8 * time.Second, CheckRedirect: denyRedirect}}
}

// serviceDomains 是 UC 单个服务的首选域名集合。
type serviceDomains struct {
	Domains []string `json:"domains"`
}

// Resolve 发送 AK 和 Bucket 查询主区域；SK 不参与路由查找。
func (r *RegionResolver) Resolve(ctx context.Context, accessKey, bucket string) (RegionRoutes, error) {
	query := url.Values{"ak": {accessKey}, "bucket": {bucket}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, regionURL+"?"+query.Encode(), nil)
	if err != nil {
		return RegionRoutes{}, regionUnavailable("request_preparation_failed", 0)
	}
	resp, err := r.http.Do(req)
	if err != nil {
		return RegionRoutes{}, regionUnavailable(logging.NetworkReason(err), 0)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return RegionRoutes{}, regionUnavailable("upstream_status", resp.StatusCode)
	}
	var result struct {
		Hosts []struct {
			Upload serviceDomains `json:"up"`
			List   serviceDomains `json:"rsf"`
			Stat   serviceDomains `json:"rs"`
		} `json:"hosts"`
	}
	body := http.MaxBytesReader(nil, resp.Body, 1<<20)
	if err := json.NewDecoder(body).Decode(&result); err != nil {
		return RegionRoutes{}, regionUnavailable(responseReadReason(err), resp.StatusCode)
	}
	if len(result.Hosts) == 0 {
		return RegionRoutes{}, regionUnavailable("empty_region_list", resp.StatusCode)
	}
	primary := result.Hosts[0]
	routes := RegionRoutes{
		List:   primary.List.origin(),
		Stat:   primary.Stat.origin(),
		Upload: primary.Upload.origin(),
	}
	if routes.List == "" || routes.Stat == "" {
		return RegionRoutes{}, regionUnavailable("missing_management_route", resp.StatusCode)
	}
	return routes, nil
}

// origin 取主域名，不使用未配置的备用或明文地址。
func (d serviceDomains) origin() string {
	if len(d.Domains) == 0 {
		return ""
	}
	value := "https://" + d.Domains[0]
	if !httpsOrigin(value) {
		return ""
	}
	return value
}

// regionUnavailable 隐藏 UC 响应、查询地址和凭证，仅提示可操作的检查项。
func regionUnavailable(reason string, status int) error {
	failure := storageFailure(Connection{}, "查询空间主区域", "region_discovery", reason, status)
	if reason == "canceled" {
		return logging.Diagnose(context.Canceled, failure)
	}
	problem := domain.Problem("STORAGE_UNAVAILABLE", "bucket", "无法查找七牛空间区域，请检查空间名称和 Access Key 后重试")
	return logging.Diagnose(problem, failure)
}
