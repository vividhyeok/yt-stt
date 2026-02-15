//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"ytstt/internal/app"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
)

func ShowSettingsDialog(owner walk.Form, current app.Config, currentKey string) (app.Config, string, bool, error) {
	cfg := current
	if cfg.OutputFormat == "" {
		cfg.OutputFormat = app.DefaultOutputFormat
	}
	if cfg.TimelineEvery < 1 {
		cfg.TimelineEvery = app.DefaultTimelineEvery
	}
	if cfg.ExchangeRateKRW <= 0 {
		cfg.ExchangeRateKRW = app.DefaultExchangeRateKRW
	}

	var dlg *walk.Dialog
	var apiKeyEdit *walk.LineEdit
	var outputDirEdit *walk.LineEdit
	var txtFormatRB *walk.RadioButton
	var mdFormatRB *walk.RadioButton
	var timelineEdit *walk.LineEdit
	var chargeEnabledCB *walk.CheckBox
	var alwaysConfirmCB *walk.CheckBox
	var thresholdEdit *walk.LineEdit
	var exchangeRateEdit *walk.LineEdit
	var openFolderCB *walk.CheckBox
	var keepCacheCB *walk.CheckBox

	saved := false
	resultCfg := cfg
	resultKey := strings.TrimSpace(currentKey)

	refreshConfirmFields := func() {
		if chargeEnabledCB == nil || alwaysConfirmCB == nil || thresholdEdit == nil {
			return
		}
		enabled := chargeEnabledCB.Checked()
		alwaysConfirmCB.SetEnabled(enabled)
		thresholdEdit.SetEnabled(enabled && !alwaysConfirmCB.Checked())
	}

	dialogDef := Dialog{
		AssignTo: &dlg,
		Title:    "설정",
		MinSize:  Size{Width: 620, Height: 420},
		Layout:   VBox{},
		Children: []Widget{
			Composite{
				Layout: Grid{Columns: 2},
				Children: []Widget{
					Label{Text: "OPENAI_API_KEY"},
					LineEdit{AssignTo: &apiKeyEdit, Text: currentKey, PasswordMode: true},

					Label{Text: "저장 폴더"},
					Composite{
						Layout: HBox{},
						Children: []Widget{
							LineEdit{AssignTo: &outputDirEdit, Text: cfg.OutputDir},
							PushButton{
								Text: "선택",
								OnClicked: func() {
									fd := new(walk.FileDialog)
									fd.Title = "저장 폴더 선택"
									if ok, err := fd.ShowBrowseFolder(dlg); err == nil && ok {
										outputDirEdit.SetText(fd.FilePath)
									}
								},
							},
						},
					},

					Label{Text: "출력 포맷"},
					Composite{
						Layout: HBox{MarginsZero: true, SpacingZero: true},
						Children: []Widget{
							RadioButton{AssignTo: &txtFormatRB, Text: "TXT"},
							RadioButton{AssignTo: &mdFormatRB, Text: "MD"},
						},
					},

					Label{Text: "N문장마다 타임라인"},
					LineEdit{AssignTo: &timelineEdit, Text: strconv.Itoa(cfg.TimelineEvery)},

					Label{Text: "과금 확인 기능"},
					CheckBox{AssignTo: &chargeEnabledCB, Text: "사용", Checked: cfg.ChargeConfirmEnabled, OnCheckedChanged: refreshConfirmFields},

					Label{Text: "항상 확인"},
					CheckBox{AssignTo: &alwaysConfirmCB, Text: "항상 확인", Checked: cfg.AlwaysConfirm, OnCheckedChanged: refreshConfirmFields},

					Label{Text: "임계값 (KRW)"},
					LineEdit{AssignTo: &thresholdEdit, Text: strconv.Itoa(cfg.ChargeThresholdKRW)},

					Label{Text: "환율 (KRW/USD)"},
					LineEdit{AssignTo: &exchangeRateEdit, Text: fmt.Sprintf("%.0f", cfg.ExchangeRateKRW)},

					Label{Text: "완료 후 폴더 열기"},
					CheckBox{AssignTo: &openFolderCB, Text: "사용", Checked: cfg.OpenFolderOnComplete},

					Label{Text: "캐시 유지"},
					CheckBox{AssignTo: &keepCacheCB, Text: "사용", Checked: cfg.KeepCache},
				},
			},
			Composite{
				Layout: HBox{},
				Children: []Widget{
					HSpacer{},
					PushButton{
						Text: "저장",
						OnClicked: func() {
							key := strings.TrimSpace(apiKeyEdit.Text())
							if key == "" {
								walk.MsgBox(dlg, "입력 오류", "API 키를 입력하세요.", walk.MsgBoxIconWarning)
								return
							}

							outputDir := strings.TrimSpace(outputDirEdit.Text())
							if outputDir == "" {
								walk.MsgBox(dlg, "입력 오류", "저장 폴더를 선택하세요.", walk.MsgBoxIconWarning)
								return
							}
							if err := os.MkdirAll(outputDir, 0o755); err != nil {
								walk.MsgBox(dlg, "입력 오류", "저장 폴더를 만들 수 없습니다.", walk.MsgBoxIconWarning)
								return
							}
							if abs, err := filepath.Abs(outputDir); err == nil {
								outputDir = abs
							}

							format := "TXT"
							if mdFormatRB != nil && mdFormatRB.Checked() {
								format = "MD"
							}
							if format != "TXT" && format != "MD" {
								walk.MsgBox(dlg, "입력 오류", "출력 포맷은 TXT 또는 MD만 가능합니다.", walk.MsgBoxIconWarning)
								return
							}

							timelineEvery, err := strconv.Atoi(strings.TrimSpace(timelineEdit.Text()))
							if err != nil || timelineEvery < 1 {
								walk.MsgBox(dlg, "입력 오류", "타임라인 문장 수는 1 이상 정수여야 합니다.", walk.MsgBoxIconWarning)
								return
							}

							threshold, err := strconv.Atoi(strings.TrimSpace(thresholdEdit.Text()))
							if err != nil || threshold < 0 {
								walk.MsgBox(dlg, "입력 오류", "임계값은 0 이상 정수여야 합니다.", walk.MsgBoxIconWarning)
								return
							}

							exchangeRate, err := strconv.ParseFloat(strings.TrimSpace(exchangeRateEdit.Text()), 64)
							if err != nil || exchangeRate <= 0 {
								walk.MsgBox(dlg, "입력 오류", "환율은 0보다 큰 숫자여야 합니다.", walk.MsgBoxIconWarning)
								return
							}

							updated := app.Config{
								OutputDir:            outputDir,
								OutputFormat:         format,
								TimelineEvery:        timelineEvery,
								ChargeConfirmEnabled: chargeEnabledCB.Checked(),
								ChargeThresholdKRW:   threshold,
								AlwaysConfirm:        alwaysConfirmCB.Checked(),
								ExchangeRateKRW:      exchangeRate,
								OpenFolderOnComplete: openFolderCB.Checked(),
								KeepCache:            keepCacheCB.Checked(),
							}
							if err := updated.Validate(); err != nil {
								walk.MsgBox(dlg, "입력 오류", err.Error(), walk.MsgBoxIconWarning)
								return
							}

							resultCfg = updated
							resultKey = key
							saved = true
							dlg.Accept()
						},
					},
					PushButton{
						Text: "취소",
						OnClicked: func() {
							dlg.Cancel()
						},
					},
				},
			},
		},
	}

	if err := dialogDef.Create(owner); err != nil {
		return current, currentKey, false, err
	}
	if strings.EqualFold(cfg.OutputFormat, "MD") {
		mdFormatRB.SetChecked(true)
	} else {
		txtFormatRB.SetChecked(true)
	}
	refreshConfirmFields()
	dlg.Run()
	return resultCfg, resultKey, saved, nil
}
