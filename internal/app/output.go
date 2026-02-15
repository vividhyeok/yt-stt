package app

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"
)

type ChunkTranscript struct {
	StartSec int
	EndSec   int
	Text     string
}

type SentenceEntry struct {
	StartSec int
	Text     string
}

type OutputPayload struct {
	Metadata        VideoMetadata
	Entries         []SentenceEntry
	SentenceEvery   int
	Format          string
	Estimate        CostEstimate
	ExchangeRateKRW float64
}

type SaveResult struct {
	ResultDir      string
	TranscriptPath string
	MetadataPath   string
}

var invalidPathChars = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1F]`)

func BuildSentenceEntries(chunks []ChunkTranscript) []SentenceEntry {
	entries := make([]SentenceEntry, 0)
	for _, chunk := range chunks {
		sentences := splitSentences(chunk.Text)
		if len(sentences) == 0 {
			continue
		}
		duration := chunk.EndSec - chunk.StartSec
		if duration < 1 {
			duration = 1
		}
		weights := make([]int, len(sentences))
		totalWeight := 0
		for i, s := range sentences {
			w := utf8.RuneCountInString(strings.TrimSpace(s))
			if w < 1 {
				w = 1
			}
			weights[i] = w
			totalWeight += w
		}
		acc := 0
		for i, sentence := range sentences {
			offset := int(math.Floor(float64(duration) * float64(acc) / float64(totalWeight)))
			entries = append(entries, SentenceEntry{
				StartSec: chunk.StartSec + offset,
				Text:     strings.TrimSpace(sentence),
			})
			acc += weights[i]
		}
	}
	return entries
}

func SaveOutputs(baseDir string, payload OutputPayload) (SaveResult, error) {
	if strings.TrimSpace(baseDir) == "" {
		return SaveResult{}, fmt.Errorf("저장 폴더가 비어 있습니다")
	}
	if payload.SentenceEvery < 1 {
		payload.SentenceEvery = 1
	}
	format := strings.ToUpper(strings.TrimSpace(payload.Format))
	if format != "TXT" && format != "MD" {
		format = "TXT"
	}
	if format == "TXT" {
		return savePlainTextNote(baseDir, payload)
	}
	if format == "MD" {
		return saveObsidianMarkdown(baseDir, payload)
	}
	return savePlainTextNote(baseDir, payload)
}

func savePlainTextNote(baseDir string, payload OutputPayload) (SaveResult, error) {
	channel := sanitizePathSegment(payload.Metadata.Channel, 36)
	title := sanitizePathSegment(payload.Metadata.Title, 60)
	videoID := sanitizePathSegment(payload.Metadata.VideoID, 16)
	noteBase := strings.TrimSpace(fmt.Sprintf("%s (%s)", title, videoID))
	if len([]rune(noteBase)) > 90 {
		noteBase = strings.TrimSpace(string([]rune(noteBase)[:90]))
		noteBase = strings.TrimRight(noteBase, ".")
	}
	if noteBase == "" {
		noteBase = "untitled"
	}

	resultDir := filepath.Join(baseDir, channel)
	if err := os.MkdirAll(resultDir, 0o755); err != nil {
		return SaveResult{}, fmt.Errorf("결과 폴더 생성 실패: %w", err)
	}

	notePath := filepath.Join(resultDir, noteBase+".txt")
	body := buildPlainTextNote(payload, noteBase)
	if err := os.WriteFile(notePath, []byte(body), 0o644); err != nil {
		return SaveResult{}, fmt.Errorf("txt 저장 실패: %w", err)
	}

	return SaveResult{
		ResultDir:      resultDir,
		TranscriptPath: notePath,
		MetadataPath:   "",
	}, nil
}

func saveObsidianMarkdown(baseDir string, payload OutputPayload) (SaveResult, error) {
	channel := sanitizePathSegment(payload.Metadata.Channel, 36)
	title := sanitizePathSegment(payload.Metadata.Title, 60)
	videoID := sanitizePathSegment(payload.Metadata.VideoID, 16)
	noteBase := strings.TrimSpace(fmt.Sprintf("%s (%s)", title, videoID))
	if len([]rune(noteBase)) > 90 {
		noteBase = strings.TrimSpace(string([]rune(noteBase)[:90]))
		noteBase = strings.TrimRight(noteBase, ".")
	}
	if noteBase == "" {
		noteBase = "untitled"
	}

	resultDir := filepath.Join(baseDir, channel)
	if err := os.MkdirAll(resultDir, 0o755); err != nil {
		return SaveResult{}, fmt.Errorf("결과 폴더 생성 실패: %w", err)
	}

	notePath := filepath.Join(resultDir, noteBase+".md")
	body := buildObsidianMarkdown(payload, noteBase)
	if err := os.WriteFile(notePath, []byte(body), 0o644); err != nil {
		return SaveResult{}, fmt.Errorf("obsidian md 저장 실패: %w", err)
	}

	return SaveResult{
		ResultDir:      resultDir,
		TranscriptPath: notePath,
		MetadataPath:   "",
	}, nil
}

func createResultDir(baseDir, channelRaw, titleRaw, videoIDRaw string) (string, error) {
	channel := sanitizePathSegment(channelRaw, 36)
	videoID := sanitizePathSegment(videoIDRaw, 16)
	titleLimits := []int{60, 44, 32, 20}

	for _, titleLimit := range titleLimits {
		title := sanitizePathSegment(titleRaw, titleLimit)
		folderName := strings.TrimSpace(fmt.Sprintf("%s (%s)", title, videoID))
		folderName = strings.TrimRight(folderName, ".")
		if len([]rune(folderName)) > 90 {
			folderName = strings.TrimSpace(string([]rune(folderName)[:90]))
			folderName = strings.TrimRight(folderName, ".")
		}
		if folderName == "" {
			folderName = "untitled"
		}

		dir := filepath.Join(baseDir, channel, folderName)
		if err := os.MkdirAll(dir, 0o755); err == nil {
			return dir, nil
		} else if !isPathTooLongError(err) {
			return "", fmt.Errorf("결과 폴더 생성 실패: %w", err)
		}
	}

	return "", fmt.Errorf("결과 경로가 너무 깁니다 (저장 폴더를 더 짧게 설정하세요)")
}

func buildTranscript(payload OutputPayload, format string) string {
	var b strings.Builder
	meta := payload.Metadata
	if format == "MD" {
		b.WriteString("# Transcript\n\n")
		b.WriteString("- Title: " + meta.Title + "\n")
		b.WriteString("- Channel: " + meta.Channel + "\n")
		b.WriteString("- Duration: " + FormatHHMMSS(meta.DurationSec) + "\n")
		b.WriteString("- URL: " + meta.URL + "\n")
		b.WriteString(fmt.Sprintf("- Timeline: every %d sentences (estimated)\n\n", payload.SentenceEvery))
	} else {
		b.WriteString("Title: " + meta.Title + "\n")
		b.WriteString("Channel: " + meta.Channel + "\n")
		b.WriteString("Duration: " + FormatHHMMSS(meta.DurationSec) + "\n")
		b.WriteString("URL: " + meta.URL + "\n")
		b.WriteString(fmt.Sprintf("Timeline: every %d sentences (estimated)\n\n", payload.SentenceEvery))
	}

	if len(payload.Entries) == 0 {
		b.WriteString("(전사 결과 없음)\n")
		return b.String()
	}

	for i := 0; i < len(payload.Entries); i += payload.SentenceEvery {
		stamp := "[" + FormatHHMMSS(payload.Entries[i].StartSec) + "]"
		if format == "MD" {
			b.WriteString("## " + stamp + "\n")
		} else {
			b.WriteString(stamp + "\n")
		}

		upper := i + payload.SentenceEvery
		if upper > len(payload.Entries) {
			upper = len(payload.Entries)
		}
		for j := i; j < upper; j++ {
			b.WriteString(fmt.Sprintf("%d) %s\n", j+1, payload.Entries[j].Text))
		}
		b.WriteString("\n")
	}
	return b.String()
}

func buildMetadataText(payload OutputPayload) string {
	meta := payload.Metadata
	est := payload.Estimate
	rate := payload.ExchangeRateKRW
	if rate <= 0 {
		rate = DefaultExchangeRateKRW
	}
	var b strings.Builder
	b.WriteString("Title: " + meta.Title + "\n")
	b.WriteString("Channel: " + meta.Channel + "\n")
	b.WriteString("Duration: " + FormatHHMMSS(meta.DurationSec) + "\n")
	b.WriteString("URL: " + meta.URL + "\n")
	b.WriteString("VideoID: " + meta.VideoID + "\n")
	b.WriteString("Model: " + TranscribeModel + "\n")
	b.WriteString(fmt.Sprintf("EstimatedCost: %d KRW (%.3f USD, %d min, rate %.2f KRW/USD)\n", est.KRW, est.USD, est.Minutes, rate))
	return b.String()
}

func buildObsidianMarkdown(payload OutputPayload, noteTitle string) string {
	meta := payload.Metadata
	est := payload.Estimate
	rate := payload.ExchangeRateKRW
	if rate <= 0 {
		rate = DefaultExchangeRateKRW
	}
	generatedAt := time.Now()
	generatedDate := generatedAt.Format("2006-01-02")

	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("title: " + yamlQuoted(noteTitle) + "\n")
	b.WriteString("channel: " + yamlQuoted(meta.Channel) + "\n")
	b.WriteString("video_id: " + yamlQuoted(meta.VideoID) + "\n")
	b.WriteString("url: " + yamlQuoted(meta.URL) + "\n")
	b.WriteString("duration: " + yamlQuoted(FormatHHMMSS(meta.DurationSec)) + "\n")
	b.WriteString("model: " + yamlQuoted(TranscribeModel) + "\n")
	b.WriteString(fmt.Sprintf("estimated_krw: %d\n", est.KRW))
	b.WriteString(fmt.Sprintf("estimated_usd: %.3f\n", est.USD))
	b.WriteString(fmt.Sprintf("exchange_rate_krw: %.2f\n", rate))
	b.WriteString("generated_at: " + yamlQuoted(generatedAt.Format(time.RFC3339)) + "\n")
	b.WriteString("generated_date: " + yamlQuoted(generatedDate) + "\n")
	b.WriteString("tags: [youtube, transcript]\n")
	b.WriteString("---\n\n")

	b.WriteString("# " + noteTitle + "\n\n")
	b.WriteString("- 제목: " + meta.Title + "\n")
	b.WriteString("- 채널: " + meta.Channel + "\n")
	b.WriteString("- 길이: " + FormatHHMMSS(meta.DurationSec) + "\n")
	b.WriteString("- 링크: " + meta.URL + "\n")
	b.WriteString("- 생성일: " + generatedDate + "\n")
	b.WriteString(fmt.Sprintf("- 타임라인: %d문장마다\n\n", payload.SentenceEvery))

	if len(payload.Entries) == 0 {
		b.WriteString("(전사 결과 없음)\n")
		return b.String()
	}

	for i := 0; i < len(payload.Entries); i += payload.SentenceEvery {
		stamp := "[" + FormatHHMMSS(payload.Entries[i].StartSec) + "]"
		b.WriteString("## " + stamp + "\n")

		upper := i + payload.SentenceEvery
		if upper > len(payload.Entries) {
			upper = len(payload.Entries)
		}
		for j := i; j < upper; j++ {
			b.WriteString(fmt.Sprintf("%d) %s\n", j+1, payload.Entries[j].Text))
		}
		b.WriteString("\n")
	}
	return b.String()
}

func buildPlainTextNote(payload OutputPayload, noteTitle string) string {
	meta := payload.Metadata
	generatedAt := time.Now().Format("2006-01-02 15:04:05")

	var b strings.Builder
	b.WriteString("Title: " + noteTitle + "\n")
	b.WriteString("OriginalTitle: " + meta.Title + "\n")
	b.WriteString("Channel: " + meta.Channel + "\n")
	b.WriteString("Duration: " + FormatHHMMSS(meta.DurationSec) + "\n")
	b.WriteString("URL: " + meta.URL + "\n")
	b.WriteString("GeneratedAt: " + generatedAt + "\n")
	b.WriteString(fmt.Sprintf("Timeline: every %d sentences (estimated)\n\n", payload.SentenceEvery))

	if len(payload.Entries) == 0 {
		b.WriteString("(전사 결과 없음)\n")
		return b.String()
	}

	for i := 0; i < len(payload.Entries); i += payload.SentenceEvery {
		stamp := "[" + FormatHHMMSS(payload.Entries[i].StartSec) + "]"
		b.WriteString(stamp + "\n")

		upper := i + payload.SentenceEvery
		if upper > len(payload.Entries) {
			upper = len(payload.Entries)
		}
		for j := i; j < upper; j++ {
			b.WriteString(fmt.Sprintf("%d) %s\n", j+1, payload.Entries[j].Text))
		}
		b.WriteString("\n")
	}
	return b.String()
}

func splitSentences(text string) []string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil
	}
	result := make([]string, 0)
	var current strings.Builder
	for _, r := range trimmed {
		current.WriteRune(r)
		if isSentenceTerminator(r) {
			s := strings.TrimSpace(current.String())
			if s != "" {
				result = append(result, s)
			}
			current.Reset()
		}
	}
	if tail := strings.TrimSpace(current.String()); tail != "" {
		result = append(result, tail)
	}
	if len(result) == 0 {
		return []string{trimmed}
	}
	return result
}

func isSentenceTerminator(r rune) bool {
	switch r {
	case '.', '!', '?', '。', '！', '？':
		return true
	default:
		return false
	}
}

func sanitizePathSegment(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	s = invalidPathChars.ReplaceAllString(s, "_")
	s = strings.TrimRight(s, ". ")
	if s == "" {
		s = "untitled"
	}
	if maxRunes <= 0 {
		return s
	}
	runes := []rune(s)
	if len(runes) > maxRunes {
		s = string(runes[:maxRunes])
		s = strings.TrimRight(strings.TrimSpace(s), ".")
	}
	if s == "" {
		s = "untitled"
	}
	if isWindowsReservedName(s) {
		s = "_" + s
	}
	return s
}

func isWindowsReservedName(name string) bool {
	n := strings.ToUpper(strings.TrimSpace(name))
	switch n {
	case "CON", "PRN", "AUX", "NUL":
		return true
	case "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9":
		return true
	case "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return true
	default:
		return false
	}
}

func isPathTooLongError(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "file name too long") ||
		strings.Contains(s, "filename or extension is too long") ||
		strings.Contains(s, "path too long")
}

func yamlQuoted(s string) string {
	escaped := strings.ReplaceAll(s, "\\", "\\\\")
	escaped = strings.ReplaceAll(escaped, "\"", "\\\"")
	return "\"" + escaped + "\""
}

func OpenFolder(path string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("explorer", path).Start()
	case "darwin":
		return exec.Command("open", path).Start()
	default:
		return exec.Command("xdg-open", path).Start()
	}
}
