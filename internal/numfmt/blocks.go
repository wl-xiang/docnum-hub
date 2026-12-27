package numfmt

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"docnumhub/internal/platform"
)

type inputBlock struct {
	Type  string          `json:"type"`
	Value json.RawMessage `json:"value,omitempty"`
}

type Block struct {
	Type  string `json:"type"`
	Value any    `json:"value,omitempty"`
}

type Result struct {
	Year           int64   `json:"year"`
	Blocks         []Block `json:"blocks"`
	FormatTemplate string  `json:"format_template"`
	PreviewSample  string  `json:"preview_sample"`
}

func bad(msg string) error { return platform.BadRequest("INVALID_TEMPLATE_BLOCKS", msg) }

func ParseAndNormalize(raw json.RawMessage, expectedYear int64, sampleNumber int64) (*Result, error) {
	trim := bytes.TrimSpace(raw)
	if len(trim) == 0 || bytes.Equal(trim, []byte("null")) {
		return nil, bad("模板画布不能为空，请添加文号、年份和必要的文字节点")
	}
	var inputs []inputBlock
	if err := json.Unmarshal(trim, &inputs); err != nil {
		return nil, bad("模板节点格式不正确")
	}
	if len(inputs) == 0 {
		return nil, bad("模板画布不能为空，请添加文号节点")
	}
	if len(inputs) > 200 {
		return nil, bad("模板节点数量过多，请精简文本")
	}
	var merged []Block
	numberCount, yearCount := 0, 0
	var year int64
	appendText := func(s string) {
		if len(merged) > 0 && merged[len(merged)-1].Type == "text" {
			merged[len(merged)-1].Value = merged[len(merged)-1].Value.(string) + s
			return
		}
		merged = append(merged, Block{Type: "text", Value: s})
	}

	for _, in := range inputs {
		switch in.Type {
		case "text":
			var s string
			if err := json.Unmarshal(in.Value, &s); err != nil {
				return nil, bad("自由文本节点的内容必须是字符串")
			}
			if strings.TrimSpace(s) == "" {
				return nil, bad("自由文本节点不能为空或只包含空格，请补充文字或删除该节点")
			}
			if utf8.RuneCountInString(s) > 100 {
				return nil, bad("单个自由文本节点不能超过 100 个字符")
			}
			if strings.ContainsAny(s, "[]") {
				return nil, bad("自由文本不能包含半角方括号 [ 或 ]，以免与内部占位符冲突；可使用中文括号 〔〕【】")
			}
			for _, r := range s {
				if unicode.IsControl(r) {
					return nil, bad("自由文本不能包含换行或不可见控制字符")
				}
			}
			appendText(s)
		case "number":
			numberCount++
			if numberCount > 1 {
				return nil, bad("每个模板必须恰好包含 1 个“文号”节点，不能放置多个")
			}
			merged = append(merged, Block{Type: "number"})
		case "year":
			yearCount++
			if yearCount > 1 {
				return nil, bad("每个模板必须恰好包含 1 个“年份”节点，不能放置多个")
			}
			var y int64
			if err := json.Unmarshal(in.Value, &y); err != nil || y < 1900 || y > 9999 {
				return nil, bad("年份必须是 1900–9999 之间的四位整数")
			}
			year = y
			merged = append(merged, Block{Type: "year", Value: y})
		default:
			return nil, bad("存在不支持的节点类型：" + in.Type + "，只支持自由文本、文号和年份")
		}
	}
	if numberCount != 1 {
		return nil, bad("模板必须恰好包含 1 个“文号”节点")
	}
	if yearCount != 1 {
		return nil, bad("模板必须包含恰好 1 个四位“年份”节点")
	}
	if expectedYear > 0 && expectedYear != year {
		return nil, bad("年份节点值必须与模板年份一致")
	}
	if len(merged) > 50 {
		return nil, bad("合并相邻文本后节点仍超过 50 个，请精简模板结构")
	}
	format := FormatFor(merged)
	if len(format) > 512 {
		return nil, bad("模板序列化后的格式长度不能超过 512 字节")
	}
	if sampleNumber <= 0 {
		sampleNumber = 1
	}
	blocksJSON, err := json.Marshal(merged)
	if err != nil {
		return nil, err
	}
	_ = blocksJSON
	return &Result{
		Year:           year,
		Blocks:         merged,
		FormatTemplate: format,
		PreviewSample:  Render(format, year, sampleNumber),
	}, nil
}

func FormatFor(blocks []Block) string {
	var b strings.Builder
	for _, blk := range blocks {
		switch blk.Type {
		case "text":
			if s, ok := blk.Value.(string); ok {
				b.WriteString(s)
			}
		case "number":
			b.WriteString("[x]")
		case "year":
			var y int64
			switch v := blk.Value.(type) {
			case int64:
				y = v
			case float64:
				y = int64(v)
			}
			fmt.Fprintf(&b, "[YEAR:%04d]", y)
		}
	}
	return b.String()
}

func Render(format string, year int64, number int64) string {
	s := strings.ReplaceAll(format, fmt.Sprintf("[YEAR:%04d]", year), strconv.FormatInt(year, 10))
	return strings.ReplaceAll(s, "[x]", strconv.FormatInt(number, 10))
}

func UnmarshalBlocks(raw string) ([]Block, error) {
	var inputs []inputBlock
	if err := json.Unmarshal([]byte(raw), &inputs); err != nil {
		return nil, err
	}
	out := make([]Block, 0, len(inputs))
	for _, in := range inputs {
		switch in.Type {
		case "text":
			var s string
			if err := json.Unmarshal(in.Value, &s); err != nil {
				return nil, err
			}
			out = append(out, Block{Type: "text", Value: s})
		case "number":
			out = append(out, Block{Type: "number"})
		case "year":
			var y int64
			if err := json.Unmarshal(in.Value, &y); err != nil {
				return nil, err
			}
			out = append(out, Block{Type: "year", Value: y})
		}
	}
	return out, nil
}

func BlocksJSON(blocks []Block) (string, error) {
	b, err := json.Marshal(blocks)
	return string(b), err
}
