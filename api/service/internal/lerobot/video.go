// 本文件只把本地解出的 RGB 像素送给固定参数的编码器，禁止从消息构造文件路径或网络地址。
package lerobot

import (
	"bytes"
	"context"
	"errors"
	"image"
	"io"
	"os"
	"os/exec"
	"strconv"

	"github.com/sunqirui1987/pi-las/api/domain"
)

// rgb 将有行填充的 ROS 图像或 JPEG、PNG 转成紧密排列的三通道像素。
func (p *picture) rgb() ([]byte, error) {
	out := make([]byte, p.width*p.height*3)
	if p.encoding == "" {
		img, _, err := image.Decode(bytes.NewReader(p.data))
		if err != nil || img.Bounds().Dx() != p.width || img.Bounds().Dy() != p.height {
			return nil, errSample
		}
		for y := range p.height {
			for x := range p.width {
				r, g, b, _ := img.At(x, y).RGBA()
				i := (y*p.width + x) * 3
				out[i] = byte(r >> 8)
				out[i+1] = byte(g >> 8)
				out[i+2] = byte(b >> 8)
			}
		}
		return out, nil
	}
	for y := range p.height {
		src := p.data[y*p.stride:]
		for x := range p.width {
			i := (y*p.width + x) * 3
			switch p.encoding {
			case "mono8", "8UC1":
				out[i] = src[x]
				out[i+1] = src[x]
				out[i+2] = src[x]
			case "rgb8", "rgba8", "bgr8", "bgra8":
				step := 3
				if p.encoding == "rgba8" || p.encoding == "bgra8" {
					step = 4
				}
				copy(out[i:i+3], src[x*step:x*step+3])
				if p.encoding[0] == 'b' {
					out[i], out[i+2] = out[i+2], out[i]
				}
			}
		}
	}
	return out, nil
}

// encodeVideo 按统一帧时钟写入独立 MP4，超时或写入失败时清理临时文件。
func (e *episode) encodeVideo(ctx context.Context, c *Channel) (body []byte, err error) {
	p := c.samples[0].image
	file, err := os.CreateTemp("", "pilas-recording-*.mp4")
	if err != nil {
		return nil, err
	}
	defer func() {
		err = errors.Join(err, os.Remove(file.Name()))
	}()
	if err := file.Close(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffmpeg",
		"-v", "error", "-nostdin", "-y",
		"-f", "rawvideo", "-pixel_format", "rgb24",
		"-video_size", strconv.Itoa(p.width)+"x"+strconv.Itoa(p.height),
		"-framerate", strconv.Itoa(e.fps), "-i", "pipe:0",
		"-an", "-threads", "2", "-c:v", "libx264",
		"-preset", "veryfast", "-crf", "18",
		"-pix_fmt", p.pixelFormat(), "-movflags", "+faststart", file.Name(),
	)
	input, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	failure := domain.Problem("INTERNAL_ERROR", "", "相机视频编码失败，请检查网关 FFmpeg 和临时空间")
	if err := cmd.Start(); err != nil {
		return nil, failure
	}
	writeErr := e.writeFrames(c, input)
	closeErr := input.Close()
	if writeErr != nil {
		cancel()
	}
	waitErr := cmd.Wait()
	if errors.Is(writeErr, errSample) {
		return nil, errSample
	}
	if writeErr != nil || closeErr != nil || waitErr != nil {
		return nil, failure
	}
	info, err := os.Stat(file.Name())
	if err != nil {
		return nil, err
	}
	if info.Size() > 128<<20 {
		return nil, errLimit
	}
	return os.ReadFile(file.Name())
}

// pixelFormat 奇数尺寸使用完整色度采样，保持真实相机尺寸。
func (p *picture) pixelFormat() string {
	if p.width%2 != 0 || p.height%2 != 0 {
		return "yuv444p"
	}
	return "yuv420p"
}

// writeFrames 逐帧解码以限制内存，重复使用最近样本时无需再次展开。
func (e *episode) writeFrames(c *Channel, w io.Writer) error {
	var pixels histogram
	var previous *picture
	var data []byte
	for i := range e.frames {
		current := c.nearest(e.timeAt(i)).image
		if current != previous {
			var err error
			data, err = current.rgb()
			if err != nil {
				return err
			}
			previous = current
		}
		pixels.observe(data)
		if _, err := w.Write(data); err != nil {
			return err
		}
	}
	e.stats[c.column()] = pixels.moments()
	return nil
}
