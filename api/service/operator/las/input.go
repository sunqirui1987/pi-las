// 本文件校验 LAS 通用 JSON、凭证边界和 TOS 地址，场景包负责具体字段。
package las

import (
	"bytes"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"

	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/service/operator"
)

// Invalid 只返回固定的参数提示，避免暴露地址、样本和密钥。
func Invalid(message string) error {
	return domain.Problem("INVALID_INPUT", "data", message)
}

// Decode 按算子结构校验字段，未展开的供应商专属选项保留原 JSON。
func Decode(data json.RawMessage, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(target) != nil {
		return Invalid("参数类型错误或包含未声明的字段，请按示例填写，密钥只在平台管理中配置")
	}
	return nil
}

// checkData 拒绝重复键、凭证字段及响应中回显的密钥，保留结果内合法的空媒体字段。
func checkData(data json.RawMessage, keys Credentials, output bool) bool {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || len(data) > operator.MaxTaskData || data[0] != '{' || !json.Valid(data) {
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	return checkValue(decoder, keys, output)
}

// checkValue 逐层扫描可扩展的规则和结果，检查转义后的实际字符串。
func checkValue(decoder *json.Decoder, keys Credentials, output bool) bool {
	token, err := decoder.Token()
	if err != nil {
		return false
	}
	switch value := token.(type) {
	case json.Delim:
		fields := make(map[string]bool)
		for decoder.More() {
			allowNull := output
			if value == '{' {
				field, err := decoder.Token()
				name, ok := field.(string)
				canonical := strings.ToLower(name)
				if err != nil || !ok || fields[canonical] || !safeText(name, keys) {
					return false
				}
				normalized := strings.ToLower(strings.ReplaceAll(name, "_", ""))
				if strings.HasSuffix(normalized, "apikey") || normalized == "authorization" {
					return false
				}
				fields[canonical] = true
				// 深度模板允许显式使用空结束帧或禁用一个输出。
				allowNull = output || name == "end_frame" || name == "disparity" || name == "depth"
			}
			if !checkValue(decoder, keys, allowNull) {
				return false
			}
		}
		_, err = decoder.Token()
		return err == nil
	case string:
		return safeText(value, keys)
	case nil:
		return output
	}
	return true
}

// safeText 防止上游通过业务字段回显实际凭证。
func safeText(value string, keys Credentials) bool {
	return (keys.APIKey == "" || !strings.Contains(value, keys.APIKey)) &&
		(keys.ArkAPIKey == "" || !strings.Contains(value, keys.ArkAPIKey))
}

// bucketName 只接受明确的桶名，禁止将用户信息或端口当作桶名。
var bucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*[a-z0-9]$`)

// TOSAddress 校验无签名、无片段的 TOS 路径。深度输出允许桶根目录。
func TOSAddress(address string, allowRoot bool) bool {
	target, err := url.Parse(address)
	if err != nil || target.Scheme != "tos" || target.User != nil || !bucketName.MatchString(target.Host) || strings.ContainsAny(address, "?#\\ ") {
		return false
	}
	for _, part := range strings.Split(target.Path, "/") {
		if part == ".." || part == "." {
			return false
		}
	}
	return allowRoot || strings.Trim(target.Path, "/") != ""
}
