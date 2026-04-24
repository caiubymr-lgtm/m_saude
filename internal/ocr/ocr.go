package ocr

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"time"
)

type Result struct {
	Text           string
	Status         string
	Engine         string
	Error          string
	DurationMillis int64
}

type Engine interface {
	Extract(ctx context.Context, content []byte, contentType string) Result
}

type Tesseract struct {
	path    string
	timeout time.Duration
}

func NewTesseract(path string, timeout time.Duration) Tesseract {
	return Tesseract{path: path, timeout: timeout}
}

func (t Tesseract) Extract(ctx context.Context, content []byte, contentType string) (result Result) {
	start := time.Now()
	result = Result{
		Status: "skipped",
		Engine: "tesseract",
	}
	defer func() {
		result.DurationMillis = time.Since(start).Milliseconds()
	}()

	if !strings.HasPrefix(strings.ToLower(contentType), "image/") {
		result.Error = "OCR only attempted for image uploads"
		return result
	}

	path := t.path
	if path == "" {
		discovered, err := exec.LookPath("tesseract")
		if err != nil {
			result.Error = "tesseract executable not configured"
			return result
		}
		path = discovered
	}

	ocrCtx := ctx
	cancel := func() {}
	if t.timeout > 0 {
		ocrCtx, cancel = context.WithTimeout(ctx, t.timeout)
	}
	defer cancel()

	tmp, err := os.CreateTemp("", "m-saude-ocr-*")
	if err != nil {
		result.Status = "failed"
		result.Error = err.Error()
		return result
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		result.Status = "failed"
		result.Error = err.Error()
		return result
	}
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		result.Status = "failed"
		result.Error = err.Error()
		return result
	}
	if err := tmp.Close(); err != nil {
		result.Status = "failed"
		result.Error = err.Error()
		return result
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ocrCtx, path, tmp.Name(), "stdout", "--psm", "6")
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		result.Status = "failed"
		if ocrCtx.Err() != nil {
			result.Error = ocrCtx.Err().Error()
			return result
		}
		message := strings.TrimSpace(stderr.String())
		if message == "" {
			message = err.Error()
		}
		result.Error = message
		return result
	}

	result.Status = "completed"
	result.Text = strings.TrimSpace(stdout.String())
	return result
}
