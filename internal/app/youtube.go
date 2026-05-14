package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type VideoMetadata struct {
	Title       string
	Channel     string
	DurationSec int
	URL         string
	VideoID     string
}

type ytDLPMetadata struct {
	Title    string  `json:"title"`
	Channel  string  `json:"channel"`
	Uploader string  `json:"uploader"`
	Duration float64 `json:"duration"`
	ID       string  `json:"id"`
}

type AudioChunk struct {
	Path     string
	Index    int
	StartSec int
	EndSec   int
}

var autoCookieBrowsers = []string{"chrome", "edge", "firefox", "brave"}

const (
	autoExtractorArgs = "youtube:player_client=android,ios,android_vr,web_safari,web,tv"
	autoImpersonate   = "chrome"
)

type ytRunOptions struct {
	CookieFromBrowser string
	CookieFile        string
	Impersonate       string
	ExtractorArgs     string
}

// withBotBypassRetry runs fn once with default options.
// If the initial attempt fails with a likely bot-check error, it retries
// with each option from buildBotBypassOptions until one succeeds.
func withBotBypassRetry[T any](fn func(opt ytRunOptions) (T, string, error)) (T, error) {
	result, rawErr, err := fn(ytRunOptions{})
	if err == nil {
		return result, nil
	}
	if !isLikelyBotCheck(rawErr) {
		return result, err
	}
	lastErr := err
	for _, opt := range buildBotBypassOptions() {
		result, _, retryErr := fn(opt)
		if retryErr == nil {
			return result, nil
		}
		lastErr = retryErr
	}

	// 모든 우회 시도 실패 시, yt-dlp 업데이트 시도
	if exe, rErr := resolveYTDLPBinary(); rErr == nil {
		if uErr := updateYTDLP(exe); uErr == nil {
			// 업데이트 성공 시, 기본 옵션으로 재시도
			result, _, retryErr := fn(ytRunOptions{})
			if retryErr == nil {
				return result, nil
			}
			// 업데이트 후 안드로이드 클라이언트로 재시도
			result, _, retryErr = fn(ytRunOptions{
				ExtractorArgs: autoExtractorArgs,
				Impersonate:   autoImpersonate,
			})
			if retryErr == nil {
				return result, nil
			}
		}
	}

	var zero T
	return zero, fmt.Errorf("%w (자동 우회 실패: yt-dlp 업데이트/쿠키파일 확인 필요)", lastErr)
}

func updateYTDLP(path string) error {
	cmd := exec.Command(path, "-U")
	hideWindow(cmd)
	return cmd.Run()
}

func FetchMetadata(url string) (VideoMetadata, error) {
	if strings.TrimSpace(url) == "" {
		return VideoMetadata{}, errors.New("링크가 비어 있습니다")
	}
	ytdlp, err := resolveYTDLPBinary()
	if err != nil {
		return VideoMetadata{}, err
	}
	return withBotBypassRetry(func(opt ytRunOptions) (VideoMetadata, string, error) {
		return fetchMetadataOnce(ytdlp, url, opt)
	})
}

func DownloadAudio(url string, tempDir string) (string, error) {
	ytdlp, err := resolveYTDLPBinary()
	if err != nil {
		return "", err
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return "", errors.New("ffmpeg 없음 (설치/동봉 필요)")
	}
	return withBotBypassRetry(func(opt ytRunOptions) (string, string, error) {
		return downloadAudioOnce(ytdlp, url, tempDir, opt)
	})
}

func fetchMetadataOnce(ytdlp string, url string, opt ytRunOptions) (VideoMetadata, string, error) {
	args := []string{"--dump-single-json", "--no-playlist", "--skip-download"}
	args = append(args, ytRunArgs(opt)...)
	args = append(args, url)

	cmd := exec.Command(ytdlp, args...)
	var out bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	hideWindow(cmd)
	if err := cmd.Run(); err != nil {
		return VideoMetadata{}, stderr.String(), fmt.Errorf("메타데이터 실패: %s", normalizeYTError(stderr.String(), err))
	}
	var meta ytDLPMetadata
	if err := json.Unmarshal(out.Bytes(), &meta); err != nil {
		return VideoMetadata{}, "", fmt.Errorf("메타데이터 파싱 실패: %w", err)
	}
	channel := strings.TrimSpace(meta.Channel)
	if channel == "" {
		channel = strings.TrimSpace(meta.Uploader)
	}
	title := strings.TrimSpace(meta.Title)
	if title == "" {
		title = "untitled"
	}
	duration := int(meta.Duration)
	if duration <= 0 {
		return VideoMetadata{}, "", errors.New("영상 길이를 확인할 수 없습니다")
	}

	return VideoMetadata{
		Title:       title,
		Channel:     defaultString(channel, "unknown_channel"),
		DurationSec: duration,
		URL:         url,
		VideoID:     defaultString(strings.TrimSpace(meta.ID), "unknown_id"),
	}, "", nil
}

func downloadAudioOnce(ytdlp string, url string, tempDir string, opt ytRunOptions) (string, string, error) {
	outputTemplate := filepath.Join(tempDir, "audio.%(ext)s")
	args := []string{
		"--no-playlist",
		"-x",
		"--audio-format", "mp3",
		"--audio-quality", "0",
		"-o", outputTemplate,
	}
	args = append(args, ytRunArgs(opt)...)
	args = append(args, url)
	cmd := exec.Command(ytdlp, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	hideWindow(cmd)
	if err := cmd.Run(); err != nil {
		return "", stderr.String(), fmt.Errorf("오디오 추출 실패: %s", normalizeYTError(stderr.String(), err))
	}

	matches, err := filepath.Glob(filepath.Join(tempDir, "audio.*"))
	if err != nil {
		return "", "", fmt.Errorf("오디오 파일 탐색 실패: %w", err)
	}
	for _, p := range matches {
		if strings.HasSuffix(p, ".part") {
			continue
		}
		if fi, statErr := os.Stat(p); statErr == nil && fi.Size() > 0 {
			return p, "", nil
		}
	}
	return "", "", errors.New("오디오 파일을 찾을 수 없습니다")
}

func SplitAudioIntoChunks(audioPath string, tempDir string, totalDurationSec int, chunkDurationSec int) ([]AudioChunk, error) {
	if chunkDurationSec < 1 {
		chunkDurationSec = DefaultChunkSeconds
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return nil, errors.New("ffmpeg 없음 (설치/동봉 필요)")
	}

	chunksDir := filepath.Join(tempDir, "chunks")
	if err := os.MkdirAll(chunksDir, 0o755); err != nil {
		return nil, fmt.Errorf("임시 청크 폴더 생성 실패: %w", err)
	}

	pattern := filepath.Join(chunksDir, "chunk_%05d.mp3")
	cmd := exec.Command(
		"ffmpeg",
		"-hide_banner",
		"-loglevel", "error",
		"-i", audioPath,
		"-f", "segment",
		"-segment_time", strconv.Itoa(chunkDurationSec),
		"-c:a", "libmp3lame",
		"-q:a", "4",
		pattern,
	)
	var stderr bytes.Buffer
	hideWindow(cmd)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("오디오 분할 실패: %s", strings.TrimSpace(stderr.String()))
	}

	paths, err := filepath.Glob(filepath.Join(chunksDir, "chunk_*.mp3"))
	if err != nil {
		return nil, fmt.Errorf("청크 목록 확인 실패: %w", err)
	}
	sort.Strings(paths)
	if len(paths) == 0 {
		return nil, errors.New("생성된 오디오 청크가 없습니다")
	}

	chunks := make([]AudioChunk, 0, len(paths))
	for i, p := range paths {
		start := i * chunkDurationSec
		end := start + chunkDurationSec
		if totalDurationSec > 0 && end > totalDurationSec {
			end = totalDurationSec
		}
		chunks = append(chunks, AudioChunk{
			Path:     p,
			Index:    i,
			StartSec: start,
			EndSec:   end,
		})
	}
	if totalDurationSec > 0 && len(chunks) > 0 {
		chunks[len(chunks)-1].EndSec = totalDurationSec
	}
	return chunks, nil
}

func normalizeYTError(stderr string, fallback error) string {
	s := strings.TrimSpace(stderr)
	if s == "" {
		return fallback.Error()
	}
	lower := strings.ToLower(s)
	switch {
	case strings.Contains(lower, "private video"):
		return "비공개 영상입니다"
	case strings.Contains(lower, "confirm you're not a bot") ||
		strings.Contains(lower, "use --cookies-from-browser") ||
		strings.Contains(lower, "cookies"):
		return "공개 영상이어도 유튜브 봇 확인으로 차단됨 (쿠키 설정 필요 가능성)"
	case strings.Contains(lower, "sign in") || strings.Contains(lower, "login"):
		return "로그인 또는 쿠키 확인이 필요합니다"
	case strings.Contains(lower, "not available in your country") || strings.Contains(lower, "geo"):
		return "지역 제한으로 접근할 수 없습니다"
	case strings.Contains(lower, "unsupported url"):
		return "유효하지 않은 링크입니다"
	case strings.Contains(lower, "video unavailable"):
		return "영상에 접근할 수 없습니다"
	default:
		lines := strings.Split(s, "\n")
		if len(lines) > 0 {
			return lines[len(lines)-1]
		}
		return s
	}
}

func isLikelyBotCheck(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	if lower == "" {
		return false
	}
	return strings.Contains(lower, "confirm you're not a bot") ||
		strings.Contains(lower, "sign in to confirm") ||
		strings.Contains(lower, "use --cookies-from-browser") ||
		strings.Contains(lower, "cookies are needed") ||
		strings.Contains(lower, "cookies") ||
		strings.Contains(lower, "403") ||
		strings.Contains(lower, "forbidden")
}

func ytRunArgs(opt ytRunOptions) []string {
	args := make([]string, 0, 8)
	if v := strings.TrimSpace(opt.CookieFromBrowser); v != "" {
		args = append(args, "--cookies-from-browser", v)
	}
	if v := strings.TrimSpace(opt.CookieFile); v != "" {
		args = append(args, "--cookies", v)
	}
	if v := strings.TrimSpace(opt.Impersonate); v != "" {
		args = append(args, "--impersonate", v)
	}
	if v := strings.TrimSpace(opt.ExtractorArgs); v != "" {
		args = append(args, "--extractor-args", v)
	}
	return args
}

func buildBotBypassOptions() []ytRunOptions {
	options := []ytRunOptions{
		{Impersonate: autoImpersonate},
		{ExtractorArgs: autoExtractorArgs},
		{Impersonate: autoImpersonate, ExtractorArgs: autoExtractorArgs},
	}

	for _, browser := range autoCookieBrowsers {
		options = append(options, ytRunOptions{CookieFromBrowser: browser})
		options = append(options, ytRunOptions{CookieFromBrowser: browser + ":Default"})
		options = append(options, ytRunOptions{CookieFromBrowser: browser, Impersonate: autoImpersonate})
		options = append(options, ytRunOptions{CookieFromBrowser: browser + ":Default", Impersonate: autoImpersonate})
		options = append(options, ytRunOptions{CookieFromBrowser: browser, ExtractorArgs: autoExtractorArgs})
		options = append(options, ytRunOptions{CookieFromBrowser: browser, Impersonate: autoImpersonate, ExtractorArgs: autoExtractorArgs})
	}

	for _, cookieFile := range discoverCookieFiles() {
		options = append(options, ytRunOptions{CookieFile: cookieFile})
		options = append(options, ytRunOptions{CookieFile: cookieFile, Impersonate: autoImpersonate})
		options = append(options, ytRunOptions{CookieFile: cookieFile, ExtractorArgs: autoExtractorArgs})
		options = append(options, ytRunOptions{CookieFile: cookieFile, Impersonate: autoImpersonate, ExtractorArgs: autoExtractorArgs})
	}
	return dedupeYtRunOptions(options)
}

func discoverCookieFiles() []string {
	candidates := make([]string, 0, 4)
	if v := strings.TrimSpace(os.Getenv("YTSTT_COOKIES_FILE")); v != "" {
		candidates = append(candidates, v)
	}
	if cwd, err := os.Getwd(); err == nil {
		candidates = append(candidates, filepath.Join(cwd, "cookies.txt"))
	}
	if cfgDir, err := configDir(); err == nil {
		candidates = append(candidates, filepath.Join(cfgDir, "cookies.txt"))
	}

	files := make([]string, 0, len(candidates))
	seen := map[string]struct{}{}
	for _, c := range candidates {
		if c == "" {
			continue
		}
		abs := c
		if p, err := filepath.Abs(c); err == nil {
			abs = p
		}
		if _, ok := seen[abs]; ok {
			continue
		}
		if info, err := os.Stat(abs); err == nil && !info.IsDir() && info.Size() > 0 {
			seen[abs] = struct{}{}
			files = append(files, abs)
		}
	}
	return files
}

func dedupeYtRunOptions(in []ytRunOptions) []ytRunOptions {
	out := make([]ytRunOptions, 0, len(in))
	seen := map[string]struct{}{}
	for _, opt := range in {
		key := strings.Join([]string{
			strings.TrimSpace(opt.CookieFromBrowser),
			strings.TrimSpace(opt.CookieFile),
			strings.TrimSpace(opt.Impersonate),
			strings.TrimSpace(opt.ExtractorArgs),
		}, "|")
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, opt)
	}
	return out
}

func resolveYTDLPBinary() (string, error) {
	// Explicit override via env var.
	if p := strings.TrimSpace(os.Getenv("YTSTT_YTDLP_PATH")); p != "" {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p, nil
		}
		return "", errors.New("YTSTT_YTDLP_PATH 경로의 yt-dlp를 찾을 수 없습니다")
	}

	// Collect all candidates.
	var candidates []string

	// 1. Same directory as this executable (bundled).
	if exe, err := os.Executable(); err == nil {
		base := filepath.Dir(exe)
		for _, name := range []string{"yt-dlp.exe", "yt-dlp"} {
			candidate := filepath.Join(base, name)
			if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
				return candidate, nil // bundled version always wins
			}
		}
	}

	// 2. All yt-dlp entries visible via PATH.
	if paths, err := exec.LookPath("yt-dlp"); err == nil {
		candidates = append(candidates, paths)
	}
	// exec.LookPath returns only the first match; scan PATH manually to find all.
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		for _, name := range []string{"yt-dlp.exe", "yt-dlp"} {
			p := filepath.Join(dir, name)
			if info, statErr := os.Stat(p); statErr == nil && !info.IsDir() {
				candidates = append(candidates, p)
			}
		}
	}

	if len(candidates) == 0 {
		return "", errors.New("yt-dlp 없음 (설치/경로 확인 필요)")
	}
	if len(candidates) == 1 {
		return candidates[0], nil
	}

	// Multiple candidates: pick the one with the newest version string.
	best := candidates[0]
	bestVer := ytdlpVersion(candidates[0])
	for _, c := range candidates[1:] {
		if ver := ytdlpVersion(c); ver > bestVer {
			bestVer = ver
			best = c
		}
	}
	return best, nil
}

// ytdlpVersion returns the version string of a yt-dlp binary (e.g. "2026.03.03").
// Returns "" on failure.
func ytdlpVersion(path string) string {
	cmd := exec.Command(path, "--version")
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func defaultString(v string, d string) string {
	if strings.TrimSpace(v) == "" {
		return d
	}
	return v
}
