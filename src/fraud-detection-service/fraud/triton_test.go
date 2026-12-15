package fraud

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

var sample = Features{7, 1, 1, 2, 149.99232, 299.98464, 16, 2, 1}

func TestBuildRequest_TritonPreprocessing_SendsRawInput(t *testing.T) {
	body, err := BuildRequest(sample, false)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"inputs":[{"name":"raw_input","shape":[1,9],"datatype":"FP32","data":[7,1,1,2,149.99232,299.98465,16,2,1]}]}`
	if string(body) != want {
		t.Errorf("BuildRequest =\n%s\nwant\n%s", body, want)
	}
}

func TestBuildRequest_ServicePreprocessing_SendsScaledInput(t *testing.T) {
	body, err := BuildRequest(sample, true)
	if err != nil {
		t.Fatal(err)
	}
	var req inferRequest
	if err := json.Unmarshal(body, &req); err != nil {
		t.Fatal(err)
	}
	in := req.Inputs[0]
	// Account ID 7 scales to (7 - 5.0575) / 2.5848779.
	if in.Name != "input" || math.Abs(float64(in.Data[0])-0.75150) > 1e-4 {
		t.Errorf("got input %q with data[0] %v, want \"input\" with 0.7515", in.Name, in.Data[0])
	}
}

func TestScore_TritonReturnsOutput_ReturnsFirstValue(t *testing.T) {
	var gotBody []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		_, _ = w.Write([]byte(`{"model_name":"fraud_ensemble","outputs":[{"name":"output","datatype":"FP32","shape":[1,1],"data":[0.28076172]}]}`))
	}))
	defer server.Close()
	client, _ := NewTritonClient(server.URL, PreprocessTriton)

	score, err := client.Score(context.Background(), sample)

	if err != nil || score != 0.28076172 || len(gotBody) == 0 {
		t.Errorf("Score = %v, %v (request body %d bytes), want 0.28076172", score, err, len(gotBody))
	}
}

func TestScore_TritonReturnsError_ReturnsError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"model not ready"}`, http.StatusServiceUnavailable)
	}))
	defer server.Close()
	client, _ := NewTritonClient(server.URL, PreprocessTriton)

	if _, err := client.Score(context.Background(), sample); err == nil {
		t.Error("Score returned no error for HTTP 503")
	}
}

func TestNewTritonClient_UnknownPreprocessing_ReturnsError(t *testing.T) {
	if _, err := NewTritonClient("http://triton", "broker"); err == nil {
		t.Error("NewTritonClient accepted an unknown preprocessing mode")
	}
}

func TestModel_PerPreprocessingMode(t *testing.T) {
	triton, _ := NewTritonClient("http://triton", PreprocessTriton)
	service, _ := NewTritonClient("http://triton", PreprocessService)
	if triton.Model() != "fraud_ensemble" || service.Model() != "fraud_model" {
		t.Errorf("Model() = %q / %q, want fraud_ensemble / fraud_model", triton.Model(), service.Model())
	}
}
