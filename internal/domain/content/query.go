package content

// query.go — 查询词解析。NX-0507 纪律:查询字符串永不进 SQL——原始
// 查询在这里被解析成字面词,每个词双引号包裹、内部双引号加倍转义,
// 拼成 FTS5 MATCH 表达式后作为参数绑定。解析失败是 typed
// SCHEMA_INVALID(词数/词长/总长超资源上限、空查询),绝不把超限
// 静默截断成另一个查询(那会让用户搜错东西而不自知)。
//
// v1 查询语义(诚实且可解释):
//   - 词按空白切分,词与词之间 AND(全部命中才算命中);
//   - 词尾 `*` 是前缀查询("nas"* 命中 naslo/nasdaq);
//   - 没有布尔运算符/字段限定/括号——那是 v1 之后的产品决策,不是
//     半实现。

import (
	"strconv"
	"strings"

	"naslo/internal/errs"
)

// parseQuery turns the raw query into an FTS5 MATCH expression of literal
// terms, enforcing the resource caps.
func parseQuery(raw string, maxBytes, maxTerms, maxTermBytes int) (string, error) {
	if len(raw) > maxBytes {
		return "", errs.E(errs.CodeSchemaInvalid,
			"content: query exceeds the length limit",
			"field", "query", "limitBytes", strconv.Itoa(maxBytes))
	}
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return "", errs.E(errs.CodeSchemaInvalid, "content: query is empty", "field", "query")
	}
	if len(fields) > maxTerms {
		return "", errs.E(errs.CodeSchemaInvalid,
			"content: query has too many terms",
			"field", "query", "limitTerms", strconv.Itoa(maxTerms))
	}
	terms := make([]string, 0, len(fields))
	for _, f := range fields {
		prefix := strings.HasSuffix(f, "*")
		word := strings.TrimSuffix(f, "*")
		if word == "" {
			return "", errs.E(errs.CodeSchemaInvalid,
				"content: a bare '*' is not a searchable term", "field", "query", "term", f)
		}
		if len(word) > maxTermBytes {
			return "", errs.E(errs.CodeSchemaInvalid,
				"content: a query term exceeds the term length limit",
				"field", "query", "limitTermBytes", strconv.Itoa(maxTermBytes))
		}
		if strings.ContainsRune(word, 0) {
			return "", errs.E(errs.CodeSchemaInvalid,
				"content: a query term contains a NUL byte", "field", "query")
		}
		term := `"` + strings.ReplaceAll(word, `"`, `""`) + `"`
		if prefix {
			term += "*"
		}
		terms = append(terms, term)
	}
	return strings.Join(terms, " AND "), nil
}
