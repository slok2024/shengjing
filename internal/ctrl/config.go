// Package ctrl 是《圣言》的后台服务控制器：负责配置持久化、数据库装载、
// HTTP 服务启停与热应用设置、局域网监听、并发限制以及运行状态汇总。
package ctrl

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// 监听地址常量。
const (
	HostLocal = "127.0.0.1" // 仅本机可访问
	HostLAN   = "0.0.0.0"   // 监听全部网卡，允许局域网内其他设备访问
)

// 默认配置与取值范围。
const (
	DefaultPort          = 17890
	DefaultMaxConcurrent = 64
	DefaultDBMaxConns    = 8

	MinMaxConcurrent = 1
	MaxMaxConcurrent = 512
	MinDBMaxConns    = 1
	MaxDBMaxConns    = 64
)

// Config 是可通过控制台调整并持久化的服务配置。
type Config struct {
	DBPath          string `json:"db_path"`           // 数据库文件路径；空字符串表示自动查找程序目录或当前目录下的 bible.db
	Host            string `json:"host"`              // 监听地址：127.0.0.1（仅本机）或 0.0.0.0（允许局域网访问）
	Port            int    `json:"port"`              // 监听端口 1-65535；0 表示自动选择空闲端口
	AutoOpenBrowser bool   `json:"auto_open_browser"` // 启动后是否自动用默认浏览器打开研读界面
	MaxConcurrent   int    `json:"max_concurrent"`    // API 最大并发请求数 1-512
	DBMaxConns      int    `json:"db_max_conns"`      // SQLite 连接池上限 1-64
}

// DefaultConfig 返回默认配置：仅本机、端口 17890、自动打开浏览器、并发 64、连接池 8。
func DefaultConfig() Config {
	return Config{
		DBPath:          "",
		Host:            HostLocal,
		Port:            DefaultPort,
		AutoOpenBrowser: true,
		MaxConcurrent:   DefaultMaxConcurrent,
		DBMaxConns:      DefaultDBMaxConns,
	}
}

// Normalize 补齐缺失字段并钳制越界数值，用于读取配置文件后的容错。
func (c Config) Normalize() Config {
	c.DBPath = strings.TrimSpace(c.DBPath)
	switch strings.ToLower(strings.TrimSpace(c.Host)) {
	case "", "127.0.0.1", "localhost", "local":
		c.Host = HostLocal
	case "0.0.0.0", "lan", "*", "any", "all":
		c.Host = HostLAN
	default:
		// 允许配置成具体网卡 IP；校验阶段再判断合法性
		c.Host = strings.TrimSpace(c.Host)
	}
	if c.Port < 0 || c.Port > 65535 {
		c.Port = DefaultPort
	}
	if c.MaxConcurrent == 0 {
		c.MaxConcurrent = DefaultMaxConcurrent
	}
	if c.MaxConcurrent < MinMaxConcurrent {
		c.MaxConcurrent = MinMaxConcurrent
	}
	if c.MaxConcurrent > MaxMaxConcurrent {
		c.MaxConcurrent = MaxMaxConcurrent
	}
	if c.DBMaxConns == 0 {
		c.DBMaxConns = DefaultDBMaxConns
	}
	if c.DBMaxConns < MinDBMaxConns {
		c.DBMaxConns = MinDBMaxConns
	}
	if c.DBMaxConns > MaxDBMaxConns {
		c.DBMaxConns = MaxDBMaxConns
	}
	return c
}

// Validate 校验配置是否可用于启动服务（适用于控制台输入与配置文件）。
func (c Config) Validate() error {
	if c.Host == "" {
		return errors.New("监听地址不能为空")
	}
	if c.Host != HostLocal && c.Host != HostLAN {
		// 允许填入本机某个网卡的 IPv4 地址
		if ip := parseIPv4(c.Host); ip == nil {
			return fmt.Errorf("监听地址 %q 无效，请填写 127.0.0.1（仅本机）或 0.0.0.0（局域网）", c.Host)
		}
	}
	if c.Port < 0 || c.Port > 65535 {
		return fmt.Errorf("端口号 %d 无效，请填写 1–65535 之间的整数", c.Port)
	}
	if c.MaxConcurrent < MinMaxConcurrent || c.MaxConcurrent > MaxMaxConcurrent {
		return fmt.Errorf("最大并发请求数需在 %d–%d 之间", MinMaxConcurrent, MaxMaxConcurrent)
	}
	if c.DBMaxConns < MinDBMaxConns || c.DBMaxConns > MaxDBMaxConns {
		return fmt.Errorf("数据库连接池上限需在 %d–%d 之间", MinDBMaxConns, MaxDBMaxConns)
	}
	return nil
}

// ConfigPath 返回配置文件位置：%APPDATA%\ShengyanBible\config.json（避免在程序目录产生额外文件）。
func ConfigPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "ShengyanBible", "config.json")
}

// LoadConfig 读取配置文件；文件不存在时返回默认配置。解析失败时同样回退默认配置并返回错误供记录。
func LoadConfig(path string) (Config, error) {
	def := DefaultConfig()
	if strings.TrimSpace(path) == "" {
		return def, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return def, nil
		}
		return def, fmt.Errorf("读取配置失败：%w", err)
	}
	cfg := def
	if err := json.Unmarshal(data, &cfg); err != nil {
		return def, fmt.Errorf("配置文件格式不正确，已使用默认配置：%w", err)
	}
	cfg = cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		return def, fmt.Errorf("配置文件内容无效，已使用默认配置：%w", err)
	}
	return cfg, nil
}

// SaveConfig 将配置写入文件（自动创建目录，先写临时文件再替换，避免半写入损坏）。
func SaveConfig(path string, cfg Config) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("未指定配置文件路径")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("创建配置目录失败：%w", err)
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("写入配置失败：%w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		// Windows 上目标文件被占用时 Rename 可能失败，退而直接覆盖写入
		if werr := os.WriteFile(path, data, 0o644); werr != nil {
			_ = os.Remove(tmp)
			return fmt.Errorf("保存配置失败：%w", werr)
		}
		_ = os.Remove(tmp)
	}
	return nil
}
