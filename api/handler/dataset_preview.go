// 本文件提供已入库数据集的有界预览。
package handler

import (
	"bytes"
	"net/http"
	"strconv"
	"time"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/dataset"
)

// PreviewDataset 返回登记目录的当前预览，不修改既有快照。
func (h *DatasetHandler) PreviewDataset(w http.ResponseWriter, r *http.Request) {
	page := 1
	if raw := r.URL.Query().Get("page"); raw != "" {
		var err error
		page, err = strconv.Atoi(raw)
		if err != nil || page < 1 {
			Error(w, domain.Problem("INVALID_INPUT", "page", "页码必须是正整数"))
			return
		}
	}
	preview, err := h.service.PreviewDataset(r.Context(), r.PathValue("dataset_id"), page)
	if err != nil {
		Error(w, err)
		return
	}
	Respond(w, http.StatusOK, preview)
}

// PreviewVideo 按存储来源返回短期播放信息或托管 MP4，禁止缓存授权结果。
func (h *DatasetHandler) PreviewVideo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	query := r.URL.Query()
	if len(query) != 3 || len(query["episode"]) != 1 || len(query["camera_key"]) != 1 || len(query["input_revision"]) != 1 {
		Error(w, domain.Problem("INVALID_INPUT", "query", "请提供唯一的 Episode、机位及索引修订"))
		return
	}
	episode, err := strconv.Atoi(query.Get("episode"))
	if err != nil || episode < 0 {
		Error(w, domain.Problem("INVALID_INPUT", "episode", "Episode 编号必须是非负整数"))
		return
	}
	playback, err := h.service.PreviewVideo(r.Context(), r.PathValue("dataset_id"), dataset.VideoSelection{
		Episode:  episode,
		Camera:   query.Get("camera_key"),
		Revision: query.Get("input_revision"),
	})
	if err != nil {
		Error(w, err)
		return
	}
	if playback.URL != "" {
		Respond(w, http.StatusOK, playback)
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	http.ServeContent(w, r, "episode.mp4", time.Time{}, bytes.NewReader(playback.MP4))
}

// PreviewTrajectory 返回指定 Episode 起始帧之后的有界数据窗口，轨迹不能进入共享缓存。
func (h *DatasetHandler) PreviewTrajectory(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	query := r.URL.Query()
	episode, err := strconv.Atoi(query.Get("episode"))
	if err != nil || episode < 0 {
		Error(w, domain.Problem("INVALID_INPUT", "episode", "Episode 编号必须是非负整数"))
		return
	}
	start, err := strconv.Atoi(query.Get("start"))
	if err != nil || start < 0 {
		Error(w, domain.Problem("INVALID_INPUT", "start", "请提供非负起始帧"))
		return
	}
	result, err := h.service.PreviewTrajectory(r.Context(), r.PathValue("dataset_id"), episode, query.Get("input_revision"), start)
	respondResult(w, http.StatusOK, result, err)
}

// PreviewDepth 只按结果与标注身份定位，允许播放器范围读取，禁止浏览器共享缓存。
func (h *DatasetHandler) PreviewDepth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	query := r.URL.Query()
	episode, err := strconv.Atoi(query.Get("episode"))
	if err != nil || episode < 0 || len(query) != 3 || len(query["episode"]) != 1 || len(query["input_revision"]) != 1 || len(query["annotation"]) != 1 || len(query.Get("input_revision")) != 64 || query.Get("annotation") == "" {
		Error(w, domain.Problem("INVALID_INPUT", "query", "请提供唯一的 Episode、修订及标注编号"))
		return
	}
	body, err := h.service.PreviewDepth(r.Context(), r.PathValue("dataset_id"), episode, query.Get("input_revision"), query.Get("annotation"))
	if err != nil {
		Error(w, err)
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	http.ServeContent(w, r, "depth.mp4", time.Time{}, bytes.NewReader(body))
}
