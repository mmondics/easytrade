package fraud

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Preprocessing modes.
const (
	// PreprocessTriton sends raw inputs to the fraud_ensemble, which scales them on Triton.
	PreprocessTriton = "triton"
	// PreprocessService scales the inputs here and sends them to fraud_model directly.
	PreprocessService = "service"
)

const requestTimeout = 2 * time.Second

// TritonClient scores features with the fraud model on Triton (KServe v2 REST API).
type TritonClient struct {
	url               string
	preprocessLocally bool
	http              *http.Client
}

// NewTritonClient returns a client for the given inference URL, e.g.
// http://svc-triton-accelerated:8000/v2/models/fraud_ensemble/infer.
func NewTritonClient(url, preprocessing string) (*TritonClient, error) {
	switch preprocessing {
	case "", PreprocessTriton, PreprocessService:
	default:
		return nil, fmt.Errorf("unknown preprocessing mode %q (want %q or %q)", preprocessing, PreprocessTriton, PreprocessService)
	}
	return &TritonClient{
		url:               url,
		preprocessLocally: preprocessing == PreprocessService,
		http:              &http.Client{Timeout: requestTimeout},
	}, nil
}

// Model is the name of the Triton model this client sends requests to.
func (c *TritonClient) Model() string {
	if c.preprocessLocally {
		return "fraud_model"
	}
	return "fraud_ensemble"
}

type inferInput struct {
	Name     string    `json:"name"`
	Shape    []int     `json:"shape"`
	Datatype string    `json:"datatype"`
	Data     []float32 `json:"data"`
}

type inferRequest struct {
	Inputs []inferInput `json:"inputs"`
}

type inferResponse struct {
	Outputs []struct {
		Data []float32 `json:"data"`
	} `json:"outputs"`
}

// BuildRequest returns the KServe v2 request body for one trade. The fraud_ensemble takes
// raw inputs as "raw_input"; fraud_model takes scaled inputs as "input".
func BuildRequest(f Features, preprocessLocally bool) ([]byte, error) {
	input := inferInput{Name: "raw_input", Shape: []int{1, len(f)}, Datatype: "FP32", Data: f[:]}
	if preprocessLocally {
		scaled := Scale(f)
		input.Name = "input"
		input.Data = scaled[:]
	}
	return json.Marshal(inferRequest{Inputs: []inferInput{input}})
}

// Score returns the model's fraud score, from 0 (normal) to 1 (suspicious).
func (c *TritonClient) Score(ctx context.Context, f Features) (float32, error) {
	body, err := BuildRequest(f, c.preprocessLocally)
	if err != nil {
		return 0, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return 0, fmt.Errorf("build Triton request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return 0, fmt.Errorf("call Triton: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return 0, fmt.Errorf("triton returned %s: %s", resp.Status, bytes.TrimSpace(msg))
	}

	var out inferResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return 0, fmt.Errorf("decode Triton response: %w", err)
	}
	if len(out.Outputs) == 0 || len(out.Outputs[0].Data) == 0 {
		return 0, fmt.Errorf("triton response has no output data")
	}
	return out.Outputs[0].Data[0], nil
}
