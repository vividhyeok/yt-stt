package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	DefaultOutputFormat      = "TXT"
	DefaultTimelineEvery     = 5
	DefaultChargeThreshold   = 500
	DefaultExchangeRateKRW   = 1400.0
	DefaultChunkSeconds      = 120
	configFileName           = "config.json"
	fallbackSecretFileName   = "secret.bin"
	keyringServiceName       = "ytstt"
	keyringOpenAIAPIKeyField = "openai_api_key"
)

// Config holds app settings managed from the settings window.
type Config struct {
	OutputDir            string  `json:"output_dir"`
	OutputFormat         string  `json:"output_format"`
	TimelineEvery        int     `json:"timeline_every"`
	ChargeConfirmEnabled bool    `json:"charge_confirm_enabled"`
	ChargeThresholdKRW   int     `json:"charge_threshold_krw"`
	AlwaysConfirm        bool    `json:"always_confirm"`
	ExchangeRateKRW      float64 `json:"exchange_rate_krw"`
	OpenFolderOnComplete bool    `json:"open_folder_on_complete"`
	KeepCache            bool    `json:"keep_cache"`
}

func DefaultConfig() Config {
	return Config{
		OutputFormat:         DefaultOutputFormat,
		TimelineEvery:        DefaultTimelineEvery,
		ChargeConfirmEnabled: true,
		ChargeThresholdKRW:   DefaultChargeThreshold,
		AlwaysConfirm:        false,
		ExchangeRateKRW:      DefaultExchangeRateKRW,
		OpenFolderOnComplete: false,
		KeepCache:            false,
	}
}

func configDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("설정 디렉터리 경로를 찾을 수 없습니다: %w", err)
	}
	dir := filepath.Join(base, "ytstt")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("설정 디렉터리를 만들 수 없습니다: %w", err)
	}
	return dir, nil
}

func configPath() (string, error) {
	d, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, configFileName), nil
}

func fallbackSecretPath() (string, error) {
	d, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, fallbackSecretFileName), nil
}

func LoadConfig() (Config, error) {
	cfg := DefaultConfig()
	p, err := configPath()
	if err != nil {
		return cfg, err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return cfg, fmt.Errorf("설정 파일을 읽을 수 없습니다: %w", err)
	}
	if len(strings.TrimSpace(string(b))) == 0 {
		return cfg, nil
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return DefaultConfig(), fmt.Errorf("설정 파일 형식이 올바르지 않습니다: %w", err)
	}

	if cfg.OutputFormat == "" {
		cfg.OutputFormat = DefaultOutputFormat
	}
	if cfg.TimelineEvery < 1 {
		cfg.TimelineEvery = DefaultTimelineEvery
	}
	if cfg.ExchangeRateKRW <= 0 {
		cfg.ExchangeRateKRW = DefaultExchangeRateKRW
	}
	if cfg.ChargeThresholdKRW < 0 {
		cfg.ChargeThresholdKRW = DefaultChargeThreshold
	}
	return cfg, nil
}

func SaveConfig(cfg Config) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	p, err := configPath()
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("설정을 저장할 수 없습니다: %w", err)
	}
	if err := os.WriteFile(p, b, 0o600); err != nil {
		return fmt.Errorf("설정 파일을 기록할 수 없습니다: %w", err)
	}
	return nil
}

func (c Config) Validate() error {
	format := strings.ToUpper(strings.TrimSpace(c.OutputFormat))
	if format != "TXT" && format != "MD" {
		return errors.New("출력 포맷은 TXT 또는 MD여야 합니다")
	}
	if c.TimelineEvery < 1 {
		return errors.New("타임라인 문장 수는 1 이상이어야 합니다")
	}
	if c.ChargeThresholdKRW < 0 {
		return errors.New("과금 확인 임계값은 0 이상이어야 합니다")
	}
	if c.ExchangeRateKRW <= 0 {
		return errors.New("환율은 0보다 커야 합니다")
	}
	return nil
}

func (c Config) ValidateReadyToRun() error {
	if err := c.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(c.OutputDir) == "" {
		return errors.New("저장 폴더가 설정되지 않았습니다")
	}
	return nil
}
