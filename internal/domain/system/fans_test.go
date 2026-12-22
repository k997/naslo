package system

// 风扇轴钉测(naslo-04ke):hwmon 发现与读取在 fixture 上竖切钉死,
// 格式取自真实 sysfs 词形(beszel agent/fans.go 行为证据 + 本机
// /sys/class/hwmon 目录结构)。验收腿:applesmc device/ 回退、
// 缺席=NULL(空集不带故障语义)、非数值 input 忽略、0 RPM 保留、
// 发现结果缓存、历史轴 round-trip(NULL 不折叠成 0)。

import (
	"context"
	"strings"
	"testing"
	"time"

	"naslo/internal/testutil"
)

// fanBaseFixture 是标准 Super I/O 芯片拓扑:name 在芯片目录,fan1 带
// label、fan2 裸索引。
const fanBaseFixture = "sys/class/hwmon/hwmon0"

func fanFixtureFiles() map[string]string {
	return map[string]string{
		"proc/stat":                          procStatFixture,
		"proc/meminfo":                       memInfoFixture,
		"sys/class/hwmon/hwmon0/name":        "nct6798\n",
		"sys/class/hwmon/hwmon0/fan1_input":  "1180\n",
		"sys/class/hwmon/hwmon0/fan1_label":  "CPU\n",
		"sys/class/hwmon/hwmon0/fan2_input":  "1417\n",
		"sys/class/hwmon/hwmon0/in0_input":   "912",
		"sys/class/hwmon/hwmon0/temp1_input": "44000",
	}
}

// TestCollectFansDiscoversLabelsAndIndices:name/label 关联钉死——有
// label 的传感器键用 label,无 label 用 fan 基名;非 fan 文件(in*/
// temp*)不进风扇轴;键升序确定性。
func TestCollectFansDiscoversLabelsAndIndices(t *testing.T) {
	c := NewCollector(fixtureSources(fanFixtureFiles()))
	s, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	want := []FanReading{
		{Name: "nct6798_CPU", RPM: 1180},
		{Name: "nct6798_fan2", RPM: 1417},
	}
	if len(s.Fans) != len(want) {
		t.Fatalf("fans = %+v, want %+v", s.Fans, want)
	}
	for i, f := range want {
		if s.Fans[i] != f {
			t.Fatalf("fans[%d] = %+v, want %+v", i, s.Fans[i], f)
		}
	}
}

// TestCollectFansApplesmcDeviceFallback:芯片目录无 fan*_input 时回退
// hwmonN/device/(applesmc 遗留拓扑);name 优先 sensor 目录(回退后
// 即 device/)。
func TestCollectFansApplesmcDeviceFallback(t *testing.T) {
	files := map[string]string{
		"proc/stat":    procStatFixture,
		"proc/meminfo": memInfoFixture,
		"sys/class/hwmon/hwmon0/device/fan1_input": "1997\n",
		"sys/class/hwmon/hwmon0/device/fan1_label": "Left Side\n",
		"sys/class/hwmon/hwmon0/device/name":       "applesmc\n",
		"sys/class/hwmon/hwmon0/name":              "applesmc\n",
	}
	c := NewCollector(fixtureSources(files))
	s, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	want := []FanReading{{Name: "applesmc_Left Side", RPM: 1997}}
	if len(s.Fans) != 1 || s.Fans[0] != want[0] {
		t.Fatalf("fans = %+v, want %+v", s.Fans, want)
	}
}

// TestCollectFansNameFallbackChain:name 文件全缺席时传感器键回落目录
// 名(beszel fans.go 同款第三回落)。
func TestCollectFansNameFallbackChain(t *testing.T) {
	files := fanFixtureFiles()
	delete(files, "sys/class/hwmon/hwmon0/name")
	delete(files, "sys/class/hwmon/hwmon0/fan1_label")
	c := NewCollector(fixtureSources(files))
	s, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if len(s.Fans) != 2 || s.Fans[0].Name != "hwmon0_fan1" || s.Fans[1].Name != "hwmon0_fan2" {
		t.Fatalf("fans = %+v, want keys hwmon0_fan1/hwmon0_fan2", s.Fans)
	}
}

// TestCollectFansAbsentIsLegal:验收腿——宿主无 hwmon 目录:采集成功、
// Fans 空、不带故障语义(缺席≠错误,不折叠成 0 RPM)。
func TestCollectFansAbsentIsLegal(t *testing.T) {
	c := NewCollector(fixtureSources(map[string]string{
		"proc/stat":    procStatFixture,
		"proc/meminfo": memInfoFixture,
	}))
	s, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("fan-absent collection must succeed: %v", err)
	}
	if len(s.Fans) != 0 {
		t.Fatalf("fans = %+v, want empty (legal absence)", s.Fans)
	}
	for _, n := range s.Notes {
		if strings.HasPrefix(n, "fans") {
			t.Fatalf("legal fan absence must not generate notes: %v", s.Notes)
		}
	}
}

// TestCollectFansIgnoresNonNumericInput:input 文件非数值 = 该传感器
// 本轮缺席(忽略),其余传感器照常,不报错。
func TestCollectFansIgnoresNonNumericInput(t *testing.T) {
	files := fanFixtureFiles()
	files["sys/class/hwmon/hwmon0/fan2_input"] = "not-a-number\n"
	c := NewCollector(fixtureSources(files))
	s, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if len(s.Fans) != 1 || s.Fans[0].Name != "nct6798_CPU" {
		t.Fatalf("fans = %+v, want only the numeric sensor", s.Fans)
	}
}

// TestCollectFansZeroRPMIsAReading:0 RPM 是真实停转风扇的读数,保留
// 在 Fans 里(缺席只能整传感器缺席,不用 0 化妆也不用 0 当缺席)。
func TestCollectFansZeroRPMIsAReading(t *testing.T) {
	files := fanFixtureFiles()
	files["sys/class/hwmon/hwmon0/fan1_input"] = "0\n"
	c := NewCollector(fixtureSources(files))
	s, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if len(s.Fans) != 2 || s.Fans[0].RPM != 0 || s.Fans[1].RPM != 1417 {
		t.Fatalf("fans = %+v, want zero RPM retained as a reading", s.Fans)
	}
}

// TestCollectFansDiscoveryCached:发现结果每进程只跑一次——第二采样的
// name 文件变化不改传感器键(键来自缓存),input 值变化照常生效
// (读数不缓存)。
func TestCollectFansDiscoveryCached(t *testing.T) {
	files := fanFixtureFiles()
	c := NewCollector(fixtureSources(files))
	base := time.Date(2026, 10, 13, 12, 0, 0, 0, time.UTC)
	c.Clock = func() time.Time { return base }

	if _, err := c.Collect(context.Background()); err != nil {
		t.Fatalf("Collect #1: %v", err)
	}
	// 发现后改名拓扑 + 更新读数:键必须沿用缓存,读数必须跟随新值。
	files["sys/class/hwmon/hwmon0/name"] = "renamed\n"
	files["sys/class/hwmon/hwmon0/fan1_input"] = "1600\n"
	c.Clock = func() time.Time { return base.Add(30 * time.Second) }
	second, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect #2: %v", err)
	}
	if len(second.Fans) != 2 {
		t.Fatalf("fans = %+v, want 2 cached sensors", second.Fans)
	}
	if second.Fans[0].Name != "nct6798_CPU" {
		t.Fatalf("sensor key = %q, want cached nct6798_CPU (discovery runs once)", second.Fans[0].Name)
	}
	if second.Fans[0].RPM != 1600 {
		t.Fatalf("rpm = %d, want fresh reading 1600 (readings are not cached)", second.Fans[0].RPM)
	}
}

// TestRecordMetricSampleFanAxis:历史轴扩展验收——有风扇的样本落
// fan_max_rpm=最高转速;无风扇的样本(NULL)读回 Fans 空,不折叠
// 成 0。升级语义:老行新列读 NULL,同词。
func TestRecordMetricSampleFanAxis(t *testing.T) {
	db := testutil.OpenControlClone(t)
	ctx := context.Background()
	base := time.Date(2026, 10, 13, 12, 0, 0, 0, time.UTC)

	withFans := sampleAt(base, nil, nil)
	withFans.Fans = []FanReading{
		{Name: "nct6798_CPU", RPM: 1180},
		{Name: "nct6798_fan2", RPM: 1417},
	}
	if _, err := RecordMetricSample(ctx, db, withFans); err != nil {
		t.Fatalf("record with fans: %v", err)
	}
	if _, err := RecordMetricSample(ctx, db, sampleAt(base.Add(time.Minute), nil, nil)); err != nil {
		t.Fatalf("record without fans: %v", err)
	}

	rows, err := ListHistory(ctx, db, HistoryQuery{})
	if err != nil {
		t.Fatalf("ListHistory: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	if len(rows[0].Fans) != 1 || rows[0].Fans[0].Name != "max" || rows[0].Fans[0].RPM != 1417 {
		t.Fatalf("fan max = %+v, want max 1417", rows[0].Fans)
	}
	if len(rows[1].Fans) != 0 {
		t.Fatalf("fan-absent row = %+v, want empty (NULL 不折叠成 0)", rows[1].Fans)
	}
}
