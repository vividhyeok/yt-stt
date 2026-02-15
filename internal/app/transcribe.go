package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"time"
)

type openAIErrorEnvelope struct {
	Error struct {
		Message string `json:"message"`
		Type    string `json:"type"`
		Code    string `json:"code"`
	} `json:"error"`
}

type transcriptionResponse struct {
	Text string `json:"text"`
}

func TranscribeChunk(ctx context.Context, apiKey string, chunkPath string) (string, error) {
	if strings.TrimSpace(apiKey) == "" {
		return "", errors.New("API 키가 비어 있습니다")
	}
	f, err := os.Open(chunkPath)
	if err != nil {
		return "", fmt.Errorf("오디오 파일 열기 실패: %w", err)
	}
	defer f.Close()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("model", TranscribeModel); err != nil {
		return "", err
	}
	if err := writer.WriteField("response_format", "json"); err != nil {
		return "", err
	}
	part, err := writer.CreateFormFile("file", "chunk.mp3")
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(part, f); err != nil {
		return "", err
	}
	if err := writer.Close(); err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.openai.com/v1/audio/transcriptions", &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", writer.FormDataContentType())

	client := &http.Client{Timeout: 8 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("OpenAI API 호출 실패: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	if resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(respBody))
		var apiErr openAIErrorEnvelope
		if json.Unmarshal(respBody, &apiErr) == nil && apiErr.Error.Message != "" {
			msg = apiErr.Error.Message
		}
		switch resp.StatusCode {
		case http.StatusUnauthorized:
			return "", errors.New("API 키가 올바르지 않거나 만료되었습니다")
		case http.StatusTooManyRequests:
			return "", errors.New("요청이 많아 전사가 지연되고 있습니다 (잠시 후 재시도)")
		default:
			return "", fmt.Errorf("OpenAI API 오류(%d): %s", resp.StatusCode, msg)
		}
	}

	var parsed transcriptionResponse
	if err := json.Unmarshal(respBody, &parsed); err == nil && strings.TrimSpace(parsed.Text) != "" {
		return strings.TrimSpace(parsed.Text), nil
	}

	trimmed := strings.TrimSpace(string(respBody))
	if trimmed == "" {
		return "", errors.New("전사 결과가 비어 있습니다")
	}
	return trimmed, nil
}
