package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"
)

type apiError struct {
	status  int
	message string
}

// There is no overall timeout: a large package may legitimately take longer than
// any fixed limit to upload. Only connecting and waiting for the response are bounded.
var client = &http.Client{
	Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   30 * time.Second,
		ResponseHeaderTimeout: 5 * time.Minute,
		ForceAttemptHTTP2:     true,
	},
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func (e *apiError) Error() string {
	if e.message == "" {
		return fmt.Sprintf("server returned %d", e.status)
	}
	return e.message
}

func (s settings) request(method, target string, payload any, out any) error {
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, s.server+target, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return do(req, out)
}

func putFile(target string, file io.Reader, size int64) (string, error) {
	req, err := http.NewRequest(http.MethodPut, target, io.NopCloser(file))
	if err != nil {
		return "", err
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", "application/octet-stream")
	var data struct {
		Key string `json:"key"`
	}
	err = do(req, &data)
	return data.Key, err
}

func do(req *http.Request, out any) error {
	resp, err := client.Do(req)
	if err != nil {
		if transport, ok := errors.AsType[*url.Error](err); ok {
			return transport.Err
		}
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	const maxResponse = 8 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return err
	}
	if len(raw) > maxResponse {
		return &apiError{status: resp.StatusCode, message: "response exceeds 8 MiB"}
	}
	var env struct {
		Success bool            `json:"success"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	decodeErr := json.Unmarshal(raw, &env)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &apiError{status: resp.StatusCode, message: env.Message}
	}
	if decodeErr != nil {
		return fmt.Errorf("decode response: %w", decodeErr)
	}
	if !env.Success {
		return &apiError{status: resp.StatusCode, message: env.Message}
	}
	if out != nil {
		if len(env.Data) == 0 || bytes.Equal(env.Data, []byte("null")) {
			return errors.New("server did not return response data")
		}
		if err := json.Unmarshal(env.Data, out); err != nil {
			return err
		}
	}
	return nil
}

func exitCode(err error) int {
	if err == nil {
		return exitOK
	}
	if api, ok := errors.AsType[*apiError](err); ok && (api.status == http.StatusUnauthorized || api.status == http.StatusForbidden) {
		return exitAuth
	}
	return exitFail
}
