package zfs

import (
	"strings"
	"testing"
	"time"
)

// 解析钉测:线形状 = 旧仓实机校正后的声明契约(池对象携带 "state" 键;
// --json-int 使计数落 JSON 整数;出处见 doc.go 钉测台账),VM 轮在本仓
// golden 上逐字复捕回填 testdata;漂移以本机捕获为准红测先行。
// 本文件钉的是 fail-closed 纪律与确认事实词形,不是对原生拼写的猜测。

func TestParsePoolStatusHealthyQuiet(t *testing.T) {
	raw := `{"pools":{"tank":{"name":"tank","state":"ONLINE","scan_stats":{"function":"NONE","state":"FINISHED","examined":884736,"to_examine":884736,"processed":884736,"errors":0},"trim_stats":{"state":"NONE","processed":0,"to_trim":0}}}}`
	f := ParsePoolStatus("tank", raw, time.Unix(1000, 0))
	if f.Health != HealthOnline {
		t.Fatalf("health = %q; want ONLINE", f.Health)
	}
	if !f.Scan.Confirmed || f.Scan.Kind != ScanNone {
		t.Fatalf("scan axis = %+v", f.Scan)
	}
	if f.Scan.Errors == nil || *f.Scan.Errors != 0 {
		t.Fatalf("scan errors = %+v; want confirmed 0", f.Scan.Errors)
	}
	if f.Live() {
		t.Fatal("a quiet pool must not read as live")
	}
}

func TestParsePoolStatusScrubActiveAndFinished(t *testing.T) {
	active := `{"pools":{"tank":{"state":"ONLINE","scan_stats":{"function":"SCRUB","state":"SCANNING","examined":1048576,"to_examine":4194304,"processed":1048576,"errors":0}}}}`
	f := ParsePoolStatus("tank", active, time.Unix(1000, 0))
	if !f.Scan.Confirmed || f.Scan.Kind != ScanScrub || f.Scan.Phase != ScanActive {
		t.Fatalf("scrub-active axis = %+v", f.Scan)
	}
	if !f.Live() {
		t.Fatal("an active scrub must read as live")
	}
	if f.Scan.TotalBytes == nil || *f.Scan.TotalBytes != 4194304 {
		t.Fatalf("to_examine = %+v", f.Scan.TotalBytes)
	}

	done := `{"pools":{"tank":{"state":"ONLINE","scan_stats":{"function":"SCRUB","state":"FINISHED","examined":4194304,"to_examine":4194304,"processed":4194304,"errors":2}}}}`
	f2 := ParsePoolStatus("tank", done, time.Unix(2000, 0))
	if !ScrubDoneToCompletion(f2.Scan) {
		t.Fatalf("finished scrub must complete: %+v", f2.Scan)
	}
	if f2.Live() {
		t.Fatal("a finished scrub must not read as live")
	}
	if f2.Scan.Errors == nil || *f.Scan.Errors == 0 && *f2.Scan.Errors != 2 {
		t.Fatalf("errors counter = %+v", f2.Scan.Errors)
	}
}

func TestParsePoolStatusResilverAndDegraded(t *testing.T) {
	raw := `{"pools":{"tank":{"state":"DEGRADED","scan_stats":{"function":"RESILVER","state":"SCANNING","processed":1048576}}}}`
	f := ParsePoolStatus("tank", raw, time.Unix(1000, 0))
	if f.Health != HealthDegraded {
		t.Fatalf("health = %q; want DEGRADED", f.Health)
	}
	if !f.Scan.Confirmed || f.Scan.Kind != ScanResilver || f.Scan.Phase != ScanActive {
		t.Fatalf("resilver axis = %+v", f.Scan)
	}
	if f.Scan.ExaminedBytes != nil {
		t.Fatalf("absent examined must stay nil, got %+v", f.Scan.ExaminedBytes)
	}
	if !f.Live() {
		t.Fatal("an active resilver must read as live")
	}
}

func TestParsePoolStatusFailClosedAxes(t *testing.T) {
	t.Run("unparsable body unknowns every axis and keeps raw", func(t *testing.T) {
		f := ParsePoolStatus("tank", `not json`, time.Unix(0, 0))
		if f.Health != HealthUnknown || f.Scan.Confirmed || f.Trim.Confirmed {
			t.Fatalf("facts = %+v", f)
		}
		if f.Scan.Raw != "not json" {
			t.Fatalf("raw evidence lost: %q", f.Scan.Raw)
		}
	})
	t.Run("missing scan_stats is not a confirmed no-scan", func(t *testing.T) {
		f := ParsePoolStatus("tank", `{"pools":{"tank":{"state":"ONLINE"}}}`, time.Unix(0, 0))
		if f.Health != HealthOnline {
			t.Fatalf("health = %q", f.Health)
		}
		if f.Scan.Confirmed {
			t.Fatal("a missing scan_stats must NOT confirm a no-scan (a build without the key would fake completions)")
		}
		if f.Live() {
			t.Fatal("an unconfirmed axis never reads as live")
		}
	})
	t.Run("unknown words only unknown their own axis", func(t *testing.T) {
		raw := `{"pools":{"tank":{"state":"ONLINE","scan_stats":{"function":"SCRUB","state":"SOME-NEW-WORD"},"trim_stats":{"state":"NONE"}}}}`
		f := ParsePoolStatus("tank", raw, time.Unix(0, 0))
		if f.Scan.Confirmed {
			t.Fatal("unknown scan phase must leave the axis unconfirmed")
		}
		if !f.Trim.Confirmed || f.Trim.Phase != TrimNotRunning {
			t.Fatalf("trim axis = %+v; the unknown scan word must not leak", f.Trim)
		}
	})
	t.Run("docs health key is the tolerated fallback only", func(t *testing.T) {
		f := ParsePoolStatus("tank", `{"pools":{"tank":{"health":"ONLINE"}}}`, time.Unix(0, 0))
		if f.Health != HealthOnline {
			t.Fatalf("health fallback = %q", f.Health)
		}
		f2 := ParsePoolStatus("tank", `{"pools":{"tank":{"state":"DEGRADED","health":"ONLINE"}}}`, time.Unix(0, 0))
		if f2.Health != HealthDegraded {
			t.Fatal("the real face's state key must win over the fallback")
		}
	})
	t.Run("null stats blocks are not confirmed", func(t *testing.T) {
		f := ParsePoolStatus("tank", `{"pools":{"tank":{"state":"ONLINE","scan_stats":null,"trim_stats":null}}}`, time.Unix(0, 0))
		if f.Scan.Confirmed || f.Trim.Confirmed {
			t.Fatalf("null stats confirmed: %+v", f)
		}
	})
}

func TestParseCountUnsetMarker(t *testing.T) {
	// 辅助层钉:非数字词面(含 "-")不冒充数值。注意 quota 未设的实机
	// 词面是 "0"(会被读成数字 0),词面语义归属性消费方,见
	// testdata/zfs-get-p-quota-word-forms.txt 与 doc.go 台账。
	if got := parseCount("-"); got != nil {
		t.Fatalf(`parseCount("-") = %+v; want nil (a non-numeric word never fakes a number)`, got)
	}
	if got := parseCount(""); got != nil {
		t.Fatalf("parseCount(\"\") = %+v; want nil", got)
	}
	if got := parseCount("1073741824"); got == nil || *got != 1073741824 {
		t.Fatalf("parseCount(int) = %+v", got)
	}
}

func TestParseDatasetList(t *testing.T) {
	raw := "tank\tno\toff\tnone\ntank/leaf0\tno\tnoauto\t/srv/nas/leaf0\ntank/leaf1\tyes\tnoauto\t/srv/nas/leaf1\n"
	rep := ParseDatasetList(raw)
	if len(rep.Rows) != 3 || rep.MalformedN != 0 {
		t.Fatalf("report = %+v", rep)
	}
	if rep.Rows[1].Name != "tank/leaf0" || rep.Rows[1].Mounted != "no" || rep.Rows[1].CanMount != "noauto" {
		t.Fatalf("row = %+v", rep.Rows[1])
	}
	if rep.Rows[2].Mounted != "yes" {
		t.Fatalf("mounted=yes row lost: %+v", rep.Rows[2])
	}
	// 字段数不符的行计数,不静默丢弃(省略行会让 fence 复核假绿)。
	rep2 := ParseDatasetList("tank\tno\toff\n")
	if rep2.MalformedN != 1 || len(rep2.Rows) != 0 {
		t.Fatalf("malformed report = %+v", rep2)
	}
	// 词表外拼写只 unknown 自己的轴。
	rep3 := ParseDatasetList("tank/leaf0\tMOUNTED\tweird\t/path\n")
	if rep3.Rows[0].Mounted != "" || rep3.Rows[0].CanMount != "" {
		t.Fatalf("out-of-vocabulary spellings must read unknown: %+v", rep3.Rows[0])
	}
}

func TestDatasetListDeterministicOrder(t *testing.T) {
	raw := "tank/b\tyes\ton\t/x\ntank/a\tno\toff\t/y\n"
	r1 := ParseDatasetList(raw)
	r2 := ParseDatasetList(raw)
	if len(r1.Rows) != 2 || r1.Rows[0].Name != "tank/a" || !strings.EqualFold(r1.Rows[0].Name, r2.Rows[0].Name) {
		t.Fatalf("order not deterministic: %+v vs %+v", r1.Rows, r2.Rows)
	}
}
