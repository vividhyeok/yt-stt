//go:build windows

package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"
	"ytstt/internal/app"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
	"github.com/lxn/win"
)

const (
	// Tune these values to quickly resize the compact main window.
	mainWindowWidth     = 300
	mainWindowHeight    = 132
	mainWindowMinWidth  = 250
	mainWindowMinHeight = 132
)

type MainApp struct {
	cfg app.Config

	mw          *walk.MainWindow
	urlEdit     *walk.LineEdit
	settingsBtn *walk.PushButton
	pasteBtn    *walk.PushButton
	startBtn    *walk.PushButton
	statusLbl   *walk.Label

	running     bool
	topMostStop chan struct{}
}

func main() {
	cfg, err := app.LoadConfig()
	if err != nil {
		cfg = app.DefaultConfig()
	}

	m := &MainApp{cfg: cfg}
	if err := m.run(); err != nil {
		walk.MsgBox(nil, "오류", err.Error(), walk.MsgBoxIconError)
	}
}

func (m *MainApp) run() error {
	mw := MainWindow{
		AssignTo: &m.mw,
		Title:    "YT STT",
		MinSize:  Size{Width: mainWindowMinWidth, Height: mainWindowMinHeight},
		Size:     Size{Width: mainWindowWidth, Height: mainWindowHeight},
		Layout:   VBox{MarginsZero: true, SpacingZero: true},
		Children: []Widget{
			Composite{
				Layout: HBox{MarginsZero: true, SpacingZero: true},
				Children: []Widget{
					LineEdit{
						AssignTo: &m.urlEdit,
						Text:     "",
					},
				},
			},
			Label{
				AssignTo: &m.statusLbl,
				Text:     "대기 중",
			},
			Composite{
				Layout: HBox{MarginsZero: true, SpacingZero: true},
				Children: []Widget{
					PushButton{
						AssignTo:  &m.settingsBtn,
						Text:      "설정",
						OnClicked: m.openSettings,
					},
					PushButton{
						AssignTo:  &m.pasteBtn,
						Text:      "붙여넣기",
						OnClicked: m.pasteFromClipboard,
					},
					PushButton{
						AssignTo:  &m.startBtn,
						Text:      "시작",
						OnClicked: m.startWorkflow,
					},
				},
			},
		},
	}

	if err := mw.Create(); err != nil {
		return err
	}
	m.applyCompactTopMostPosition()
	m.startTopMostKeeper()

	m.mw.Run()
	return nil
}

func (m *MainApp) openSettings() {
	// Avoid topmost z-order toggling while interacting with settings controls.
	m.stopTopMostKeeper()
	defer func() {
		m.forceTopMost()
		m.startTopMostKeeper()
	}()

	key, _ := app.LoadAPIKey()
	updatedCfg, updatedKey, saved, err := ShowSettingsDialog(m.mw, m.cfg, key)
	if err != nil {
		m.setStatusDirect("오류: 설정 창을 열 수 없음")
		walk.MsgBox(m.mw, "오류", err.Error(), walk.MsgBoxIconError)
		return
	}
	if !saved {
		return
	}
	if err := app.SaveConfig(updatedCfg); err != nil {
		m.setStatusDirect("오류: 설정 저장 실패")
		walk.MsgBox(m.mw, "오류", err.Error(), walk.MsgBoxIconError)
		return
	}
	if err := app.SaveAPIKey(strings.TrimSpace(updatedKey)); err != nil {
		m.setStatusDirect("오류: API 키 저장 실패")
		walk.MsgBox(m.mw, "오류", err.Error(), walk.MsgBoxIconError)
		return
	}
	m.cfg = updatedCfg
	m.setStatusDirect("설정 저장됨")
}

func (m *MainApp) startWorkflow() {
	if m.running {
		return
	}

	url := strings.TrimSpace(m.urlEdit.Text())
	if url == "" {
		m.setStatusDirect("오류: 링크를 입력하세요")
		return
	}
	if err := m.cfg.ValidateReadyToRun(); err != nil {
		m.setStatusDirect("오류: " + err.Error() + " (설정 확인)")
		return
	}

	apiKey, _ := app.LoadAPIKey()
	if strings.TrimSpace(apiKey) == "" {
		m.setStatusDirect("오류: API 키 없음 (설정에서 입력)")
		return
	}

	m.running = true
	m.startBtn.SetEnabled(false)
	m.settingsBtn.SetEnabled(false)
	if m.pasteBtn != nil {
		m.pasteBtn.SetEnabled(false)
	}
	m.setStatusDirect("메타데이터 확인 중...")

	cfgSnapshot := m.cfg
	go m.runPipeline(url, apiKey, cfgSnapshot)
}

func (m *MainApp) runPipeline(url string, apiKey string, cfg app.Config) {
	defer m.finishRun()

	m.setStatus("메타데이터 확인 중...")
	meta, err := app.FetchMetadata(url)
	if err != nil {
		m.setStatus("오류: " + err.Error())
		return
	}

	est := app.EstimateCost(meta.DurationSec, cfg.ExchangeRateKRW)
	m.setStatus(fmt.Sprintf("예상 비용 계산 완료 (%d원, 추정)", est.KRW))

	if cfg.ChargeConfirmEnabled {
		needConfirm := cfg.AlwaysConfirm || est.KRW >= cfg.ChargeThresholdKRW
		if needConfirm {
			if !m.askChargeConfirm(meta, est, cfg.ExchangeRateKRW) {
				m.setStatus("취소됨")
				return
			}
		}
	}

	tempDir, err := os.MkdirTemp("", "ytstt-*")
	if err != nil {
		m.setStatus("오류: 임시 폴더 생성 실패")
		return
	}
	if !cfg.KeepCache {
		defer os.RemoveAll(tempDir)
	}

	m.setStatus("오디오 추출 중...")
	audioPath, err := app.DownloadAudio(url, tempDir)
	if err != nil {
		m.setStatus("오류: " + err.Error())
		return
	}

	m.setStatus("오디오 분할 중...")
	chunks, err := app.SplitAudioIntoChunks(audioPath, tempDir, meta.DurationSec, app.DefaultChunkSeconds)
	if err != nil {
		m.setStatus("오류: " + err.Error())
		return
	}

	ctx := context.Background()
	chunkTexts := make([]app.ChunkTranscript, 0, len(chunks))
	for i, c := range chunks {
		m.setStatus(fmt.Sprintf("전사 중... (chunk %d/%d)", i+1, len(chunks)))
		text, err := app.TranscribeChunk(ctx, apiKey, c.Path)
		if err != nil {
			m.setStatus("오류: " + err.Error())
			return
		}
		chunkTexts = append(chunkTexts, app.ChunkTranscript{
			StartSec: c.StartSec,
			EndSec:   c.EndSec,
			Text:     text,
		})
	}

	entries := app.BuildSentenceEntries(chunkTexts)
	payload := app.OutputPayload{
		Metadata:        meta,
		Entries:         entries,
		SentenceEvery:   cfg.TimelineEvery,
		Format:          cfg.OutputFormat,
		Estimate:        est,
		ExchangeRateKRW: cfg.ExchangeRateKRW,
	}

	m.setStatus("파일 저장 중...")
	saved, err := app.SaveOutputs(cfg.OutputDir, payload)
	if err != nil {
		m.setStatus("오류: " + err.Error())
		return
	}

	if cfg.OpenFolderOnComplete {
		_ = app.OpenFolder(saved.ResultDir)
	}
	m.setStatus("완료: 저장됨")
}

func (m *MainApp) askChargeConfirm(meta app.VideoMetadata, est app.CostEstimate, exchangeRate float64) bool {
	resultCh := make(chan bool, 1)
	m.syncUI(func() {
		msg := fmt.Sprintf(
			"제목: %s\n채널: %s\n길이: %s\n\n예상 API 사용 금액: %d원 (추정)\n기준: %.0f KRW/USD, %d분 x $0.003\n\n계속 진행하시겠습니까?",
			meta.Title,
			meta.Channel,
			app.FormatHHMMSS(meta.DurationSec),
			est.KRW,
			exchangeRate,
			est.Minutes,
		)
		ret := walk.MsgBox(m.mw, "과금 확인", msg, walk.MsgBoxIconQuestion|walk.MsgBoxYesNo)
		resultCh <- ret == walk.DlgCmdYes
	})
	return <-resultCh
}

func (m *MainApp) finishRun() {
	m.syncUI(func() {
		m.running = false
		m.startBtn.SetEnabled(true)
		m.settingsBtn.SetEnabled(true)
		if m.pasteBtn != nil {
			m.pasteBtn.SetEnabled(true)
		}
	})
}

func (m *MainApp) setStatus(message string) {
	m.syncUI(func() {
		m.statusLbl.SetText(message)
	})
}

func (m *MainApp) setStatusDirect(message string) {
	if m.statusLbl != nil {
		m.statusLbl.SetText(message)
	}
}

func (m *MainApp) syncUI(fn func()) {
	if m.mw == nil {
		return
	}
	m.mw.Synchronize(fn)
}

func (m *MainApp) applyCompactTopMostPosition() {
	if m.mw == nil {
		return
	}
	b := m.mw.Bounds()
	y := b.Y
	if y < 0 {
		y = 40
	}
	screenW := int(win.GetSystemMetrics(win.SM_CXSCREEN))
	targetW := mainWindowWidth
	if screenW > 0 && targetW > screenW {
		targetW = screenW
	}
	x := 0
	if screenW > targetW {
		x = (screenW - targetW) / 2
	}
	_ = m.mw.SetBounds(walk.Rectangle{X: x, Y: y, Width: targetW, Height: mainWindowHeight})
	m.forceTopMost()
}

func (m *MainApp) pasteFromClipboard() {
	text, err := walk.Clipboard().Text()
	if err != nil {
		m.setStatusDirect("오류: 클립보드 읽기 실패")
		return
	}
	text = strings.TrimSpace(text)
	if text == "" {
		m.setStatusDirect("오류: 클립보드가 비어 있음")
		return
	}
	_ = m.urlEdit.SetText(text)
	m.setStatusDirect("클립보드 붙여넣기 완료")
}

func (m *MainApp) forceTopMost() {
	if m.mw == nil {
		return
	}
	h := m.mw.Handle()
	if h == 0 {
		return
	}
	// Reset Z-order then set topmost again for environments where topmost gets dropped.
	win.SetWindowPos(
		h,
		win.HWND_NOTOPMOST,
		0, 0, 0, 0,
		win.SWP_NOMOVE|win.SWP_NOSIZE|win.SWP_NOACTIVATE|win.SWP_SHOWWINDOW,
	)
	win.SetWindowPos(
		h,
		win.HWND_TOPMOST,
		0, 0, 0, 0,
		win.SWP_NOMOVE|win.SWP_NOSIZE|win.SWP_NOACTIVATE|win.SWP_SHOWWINDOW,
	)
}

func (m *MainApp) startTopMostKeeper() {
	if m.mw == nil || m.topMostStop != nil {
		return
	}
	stopCh := make(chan struct{})
	m.topMostStop = stopCh
	m.mw.Closing().Attach(func(canceled *bool, reason walk.CloseReason) {
		m.stopTopMostKeeper()
	})

	go func() {
		ticker := time.NewTicker(1200 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				m.syncUI(func() {
					m.forceTopMost()
				})
			case <-stopCh:
				return
			}
		}
	}()
}

func (m *MainApp) stopTopMostKeeper() {
	if m.topMostStop == nil {
		return
	}
	close(m.topMostStop)
	m.topMostStop = nil
}
