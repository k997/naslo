package system

// fans.go — 风扇转速轴(naslo-04ke,docs/architecture.md §10 "风扇默认
// 监控")。hwmon sysfs 发现+读取仿写自 beszel agent/fans.go(MIT,
// Copyright (c) 2024 henrygd,commit bb23f99;来源登记 THIRD_PARTY_
// NOTICES.md):/sys/class/hwmon 的 fan*_input 发现、name/label 关联、
// applesmc device/ 回退与发现结果缓存沿其行为;缺席=NULL 语义与采集
// 节奏按本域 metrics.go 既有纪律重写。
//
// 发现与命名(beszel 行为,实格式见 fixture):
//   - 逐 /sys/class/hwmon 条目在芯片目录内找 fan*_input 文件;
//   - 部分遗留驱动(典型 applesmc)注册了 hwmon 类设备却把风扇属性
//     建在父平台设备上,sysfs 里即 hwmonN/device/——芯片目录没有
//     fan*_input 时回退扫 device/ 子目录;
//   - 芯片名取 sensor 目录的 name 文件(device/ 回退后优先),空则
//     芯片目录 name,仍空则目录名(hwmon0);传感器键 = 芯片名 "_" +
//     label 文件内容(空则 fan 基名,如 fan1)。
//
// 缺席词汇(与 Temps 同族):hwmon 目录整体缺席或无任何 fan 传感器 =
// 合法缺席(无风扇是宿主的事实,VM 常态),Fans 为空不带故障语义;
// 发现后的单传感器 input 读失败/非数值 = 该传感器本轮缺席(忽略,
// beszel 同款);0 RPM 是合法读数(真实停转的风扇),照入 Fans。

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// FanReading 是一个风扇传感器的一次转速读数。
type FanReading struct {
	// Name 是稳定身份键:芯片名_label(有 label)或芯片名_fan 基名。
	Name string
	// RPM 是转速读数;0 是合法读数(停转的风扇),不是缺席。
	RPM uint64
}

// fanSensor 是发现阶段的产物:一个 fan*_input 的稳定键与读取路径。
type fanSensor struct {
	key  string
	path string
}

// discoverHwmonFans 扫描 hwmon 根下的全部风扇传感器。目录不存在 = 能力
// 缺席,返回空集不带错误;其他读取失败如实上抛(由调用方缓存)。
func (s Sources) discoverHwmonFans(root string) ([]fanSensor, error) {
	entries, err := s.readDir(root)
	if err != nil {
		return nil, fmt.Errorf("system: hwmon scan: %w", err)
	}
	var sensors []fanSensor
	for _, entry := range entries {
		chipDir := filepath.Join(root, entry)
		sensorDir := chipDir
		inputs := fanInputFiles(s, sensorDir)

		// applesmc 类遗留驱动回退:芯片目录无 fan*_input 时,风扇
		// 属性挂在 hwmonN/device/ 平台设备目录上(beszel fans.go)。
		if len(inputs) == 0 {
			deviceDir := filepath.Join(chipDir, "device")
			if deviceInputs := fanInputFiles(s, deviceDir); len(deviceInputs) > 0 {
				sensorDir = deviceDir
				inputs = deviceInputs
			}
		}

		chipName := s.readTrimmed(filepath.Join(sensorDir, "name"))
		if chipName == "" {
			chipName = s.readTrimmed(filepath.Join(chipDir, "name"))
		}
		if chipName == "" {
			chipName = entry
		}
		for _, input := range inputs {
			base := strings.TrimSuffix(input, "_input")
			label := s.readTrimmed(filepath.Join(sensorDir, base+"_label"))
			key := chipName + "_" + base
			if label != "" {
				key = chipName + "_" + label
			}
			sensors = append(sensors, fanSensor{key: key, path: filepath.Join(sensorDir, input)})
		}
	}
	return sensors, nil
}

// fanInputFiles 返回目录内匹配 fan*_input 的文件名(升序;与
// filepath.Glob "fan*_input" 同口径:fan 前缀 + _input 后缀)。
func fanInputFiles(s Sources, dir string) []string {
	names, err := s.readDir(dir)
	if err != nil {
		return nil
	}
	var inputs []string
	for _, name := range names {
		if strings.HasPrefix(name, "fan") && strings.HasSuffix(name, "_input") {
			inputs = append(inputs, name)
		}
	}
	return inputs
}

// readTrimmed 是发现阶段的尽力读:name/label 缺席或不可读 = 空串
// (beszel ReadStringFile 同款;命名身份回落既定次序)。
func (s Sources) readTrimmed(path string) string {
	data, err := s.readFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// fanScan 是 Collector 侧的风扇发现缓存:拓扑发现每进程只跑一次
// (beszel sync.OnceValues 同款;hwmon 拓扑随驱动加载而定,采集节律
// 内视为常量,读 fan*_input 每轮照读)。
type fanScan struct {
	once    sync.Once
	sensors []fanSensor
	err     error
}

// collectFans 读一轮风扇转速:发现失败记 Note 整轴缺席;逐传感器读
// input 文件,读失败/非数值忽略(该传感器缺席),0 RPM 保留。结果按
// Name 升序,确定性输出。
func (c *Collector) collectFans(s *Sample) {
	c.fans.once.Do(func() {
		c.fans.sensors, c.fans.err = c.Sources.discoverHwmonFans(filepath.Join(c.sysRoot(), "class", "hwmon"))
	})
	if c.fans.err != nil {
		s.Notes = append(s.Notes, fmt.Sprintf("fans: %v", c.fans.err))
		return
	}
	for _, sensor := range c.fans.sensors {
		data, err := c.readFile(sensor.path)
		if err != nil {
			continue
		}
		rpm, err := strconv.ParseUint(strings.TrimSpace(string(data)), 10, 64)
		if err != nil {
			continue
		}
		s.Fans = append(s.Fans, FanReading{Name: sensor.key, RPM: rpm})
	}
	sort.Slice(s.Fans, func(i, j int) bool { return s.Fans[i].Name < s.Fans[j].Name })
}
