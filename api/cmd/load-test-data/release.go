// 本文件仅在七牛缺少对象时从固定公开发布版补齐，退出时清理临时下载。
package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
	"github.com/sunqirui1987/pi-las/api/storage"
)

const (
	releaseURL    = "https://api.github.com/repos/sunqirui1987/pi-las/releases/assets/975702441"
	releaseSize   = 255346009
	releaseDigest = "7c224e3bcf5d35651f0147159281c779b0dd86b9aca084563f4f5b6ad683b91f"
)

// ensureRelease 先核对远端，再按缺失集合补传。只有全部对象的大小与指纹一致才允许登记。
func ensureRelease(ctx context.Context, service *dataset.PublicRecordingService, root storage.Location, localRelease bool) error {
	missing, err := service.Missing(ctx, root)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "七牛实录共 72 个对象，复用 %d 个，待上传 %d 个。\n", 72-missing, missing)
	if missing == 0 {
		return nil
	}
	if err := uploadRelease(ctx, service, root, localRelease); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "七牛实录补传完成，正在复核对象。")
	missing, err = service.Missing(ctx, root)
	if err != nil {
		return err
	}
	if missing != 0 {
		return domain.Problem("INVALID_SAMPLE", "storage", "七牛对象尚未全部核实，请重新执行 testdata")
	}
	return nil
}

// uploadRelease 优先使用源码验收提供的本地发布文件，两种来源都按同一内置清单预检。
func uploadRelease(ctx context.Context, service *dataset.PublicRecordingService, root storage.Location, localRelease bool) error {
	if localRelease {
		dir, err := os.OpenRoot("test_data")
		if err == nil {
			defer dir.Close()
			fmt.Fprintln(os.Stderr, "正在校验本地 test_data 实录，通过后补传七牛。")
			return service.Upload(ctx, root, dir.FS())
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return domain.Problem("INVALID_SAMPLE", "release", "无法打开本地 test_data，请检查目录后重试")
		}
	}
	file, err := os.CreateTemp("", "pilas-release-*.zip")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if err := downloadRelease(ctx, file); err != nil {
		return err
	}
	reader, err := zip.NewReader(file, releaseSize)
	if err != nil {
		return err
	}
	source, err := fs.Sub(reader, "test_data")
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "实录发布包校验通过，正在核对文件并补传七牛。")
	return service.Upload(ctx, root, source)
}

// downloadRelease 仅请求一次发布附件地址，分段下载后校验整包，避免慢连接阻断首次准备。
func downloadRelease(ctx context.Context, out *os.File) error {
	const chunk = 1 << 20
	fmt.Fprintf(os.Stderr, "正在从 GitHub 下载实录发布包（约 %d MiB）。\n", (releaseSize+chunk/2)/chunk)
	failed := domain.Problem("INVALID_SAMPLE", "release", "实录发布包下载失败，请检查到 GitHub 发布附件的网络后重试")
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, releaseURL, nil)
	if err != nil {
		return failed
	}
	request.Header.Set("Accept", "application/octet-stream")
	request.Header.Set("Range", "bytes=0-0")
	client := &http.Client{Timeout: 90 * time.Second}
	first, err := client.Do(request)
	if err != nil {
		return failed
	}
	first.Body.Close()
	if first.StatusCode != http.StatusPartialContent || first.Request.URL.Scheme != "https" {
		return failed
	}
	url := first.Request.URL.String()
	group, work := errgroup.WithContext(ctx)
	group.SetLimit(12)
	var downloaded atomic.Int64
	go reportDownloadProgress(work, &downloaded)
	for start := int64(0); start < releaseSize && work.Err() == nil; start += chunk {
		group.Go(func() error {
			end := min(releaseSize, start+chunk) - 1
			for range 3 {
				if work.Err() != nil {
					return failed
				}
				if fetchRange(work, client, url, out, start, end) {
					downloaded.Add(end - start + 1)
					return nil
				}
			}
			return failed
		})
	}
	if err := group.Wait(); err != nil {
		return err
	}
	if downloaded.Load() != releaseSize {
		return failed
	}
	fmt.Fprintln(os.Stderr, "实录发布包下载完成，正在校验 SHA-256。")
	hash := sha256.New()
	n, err := io.Copy(hash, io.NewSectionReader(out, 0, releaseSize))
	if err != nil || n != releaseSize || fmt.Sprintf("%x", hash.Sum(nil)) != releaseDigest {
		return domain.Problem("INVALID_SAMPLE", "release", "实录发布包 SHA-256 校验失败，请重新执行 testdata")
	}
	return nil
}

// reportDownloadProgress 只统计已写入的完整分段，忽略正在重试的字节。
func reportDownloadProgress(ctx context.Context, downloaded *atomic.Int64) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			n := downloaded.Load()
			fmt.Fprintf(os.Stderr, "实录发布包已下载 %.1f / %.1f MiB（%.0f%%）。\n", float64(n)/(1<<20), float64(releaseSize)/(1<<20), 100*float64(n)/releaseSize)
		}
	}
}

// fetchRange 只重试公开只读请求，禁止输出重定向链接或响应正文。
func fetchRange(ctx context.Context, client *http.Client, url string, out *os.File, start, end int64) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))
	response, err := client.Do(req)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusPartialContent || response.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", start, end, releaseSize) {
		return false
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, end-start+2))
	if err != nil || int64(len(data)) != end-start+1 {
		return false
	}
	_, err = out.WriteAt(data, start)
	return err == nil
}
