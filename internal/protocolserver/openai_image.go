package protocolserver

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/openai/openai-go/v4"
	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/imagestore"

	"github.com/tingly-dev/tingly-box/internal/forwarding"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/stream"
	"github.com/tingly-dev/tingly-box/internal/typ"
	"github.com/tingly-dev/tingly-box/internal/vision/imagegen"
)

// HandleOpenAIImageGeneration serves OpenAI-compatible image generation requests
// against the upstream POST /v1/images/generations endpoint. The request is
// forwarded as-is; tingly-box does not probe whether the upstream prefers the
// dedicated images endpoint or the Responses API — the caller chooses the
// surface and the corresponding tingly-box route.
//
// Exposed via the mixin route group, but gated on TransportImageGen: only
// scenarios whose descriptor declares it can reach this endpoint. The
// canonical home is the dedicated `imagegen` scenario.
func (ph *ProtocolHandler) HandleOpenAIImageGeneration(c *gin.Context) {
	scenario := c.Param("scenario")
	scenarioType := typ.RuleScenario(scenario)

	if !IsValidRuleScenario(scenarioType) {
		writeErrorResponse(c, http.StatusBadRequest, ErrorResponse{
			Error: ErrorDetail{
				Message: fmt.Sprintf("invalid scenario: %s", scenario),
				Type:    "invalid_request_error",
			},
		})
		return
	}

	if !typ.ScenarioSupportsTransport(scenarioType, typ.TransportImageGen) {
		writeErrorResponse(c, http.StatusBadRequest, ErrorResponse{
			Error: ErrorDetail{
				Message: fmt.Sprintf("scenario %s does not support image generation", scenario),
				Type:    "invalid_request_error",
			},
		})
		return
	}

	bodyBytes, err := c.GetRawData()
	if err != nil {
		writeErrorResponse(c, http.StatusBadRequest, ErrorResponse{
			Error: ErrorDetail{
				Message: "Failed to read request body: " + err.Error(),
				Type:    "invalid_request_error",
			},
		})
		return
	}

	var req openai.ImageGenerateParams
	if err := parseImageGenerationRequest(bodyBytes, &req); err != nil {
		writeErrorResponse(c, http.StatusBadRequest, ErrorResponse{
			Error: ErrorDetail{
				Message: "Invalid request body: " + err.Error(),
				Type:    "invalid_request_error",
			},
		})
		return
	}

	if string(req.Model) == "" {
		writeErrorResponse(c, http.StatusBadRequest, ErrorResponse{
			Error: ErrorDetail{
				Message: "Model is required",
				Type:    "invalid_request_error",
			},
		})
		return
	}

	if req.Prompt == "" {
		writeErrorResponse(c, http.StatusBadRequest, ErrorResponse{
			Error: ErrorDetail{
				Message: "Prompt is required",
				Type:    "invalid_request_error",
			},
		})
		return
	}

	requestModel := req.Model
	responseModel := requestModel

	rule, err := ph.determineRuleWithScenario(c, scenarioType, requestModel)
	if err != nil {
		writeErrorResponse(c, http.StatusBadRequest, ErrorResponse{
			Error: ErrorDetail{
				Message: err.Error(),
				Type:    "invalid_request_error",
			},
		})
		return
	}

	provider, selectedService, err := ph.selectServiceForImageGeneration(c, scenarioType, rule)
	if err != nil {
		writeSelectionError(c, err)
		return
	}

	// Resolve dual endpoint: when the provider has an OpenAI-compatible
	// dual URL configured, route there natively to avoid a transform.
	provider = provider.ResolveStyle(protocol.APIStyleOpenAI)

	actualModel := selectedService.Model
	req.Model = openai.ImageModel(actualModel)
	// Reject unsupported combinations as a caller error before any billable call.
	if err := imagegen.GenerationOutput(&req).ValidateRoute(imagegen.DetectVendor(provider), actualModel); err != nil {
		writeErrorResponse(c, http.StatusBadRequest, ErrorResponse{Error: ErrorDetail{Message: err.Error(), Type: "invalid_request_error"}})
		return
	}

	sessionID := resolveSessionID(c, &req)
	c.Request = c.Request.WithContext(typ.WithSessionID(c.Request.Context(), sessionID))

	SetTrackingContext(c, rule, provider, actualModel, responseModel, false)

	fc := forwarding.NewForwardContext(c.Request.Context(), provider)

	// The OpenAI client wrapper handles vendor fragmentation internally:
	// OpenAI-compatible providers go straight through the SDK, DashScope and
	// MiniMax are dispatched to their native imagegen adapters, and Codex
	// (ChatGPT OAuth) uses Responses or native Images for GIF. The handler stays uniform.
	wrapper := ph.deps.ClientPool.GetOpenAIClient(c.Request.Context(), provider, actualModel)
	resp, cancel, err := forwarding.ForwardOpenAIImageGeneration(fc, wrapper, &req)
	if cancel != nil {
		defer cancel()
	}
	if err != nil {
		usage := protocol.NewTokenUsageWithCache(0, 0, 0)
		ph.trackUsageWithTokenUsage(c, usage, err)
		logrus.Errorf("Failed to forward image generation request: %v", err)
		stream.SendForwardingError(c, err)
		return
	}

	usage := protocol.NewTokenUsageWithCache(int(resp.Usage.InputTokens), int(resp.Usage.OutputTokens), 0)
	ph.trackUsageWithTokenUsage(c, usage, nil)

	// Persist generated images under the config image directory (best-effort).
	ph.persistImageGeneration(c.Request.Context(), &req, resp)

	c.JSON(http.StatusOK, resp)
}

// The SDK has no reasoning_effort field on Images params. Decode this gateway
// extension explicitly and carry it unchanged to the selected backend.
func parseImageGenerationRequest(body []byte, req *openai.ImageGenerateParams) error {
	if err := json.Unmarshal(body, req); err != nil {
		return err
	}
	var extension struct {
		ReasoningEffort string           `json:"reasoning_effort"`
		Stream          bool             `json:"stream"`
		Svg             *json.RawMessage `json:"svg"`
		PromptRewriter  *json.RawMessage `json:"prompt_rewriter"`
		FrameCount      *int64           `json:"frame_count"`
		FrameDuration   *int64           `json:"frame_duration_ms"`
	}
	if err := json.Unmarshal(body, &extension); err != nil {
		return err
	}
	imagegen.SetReasoningEffort(req, extension.ReasoningEffort)
	output := imagegen.GenerationOutput(req)
	output.Stream = extension.Stream
	output.HasSVG = extension.Svg != nil
	output.PromptRewriter = extension.PromptRewriter != nil
	return output.Validate()
}

// persistImageGeneration saves generated images and their prompts under the
// configured image directory (configDir/image/YYYY-MM/). It is best-effort:
// any failure is logged but never blocks the response to the caller.
//
// This used to live inside the Codex client and wrote to .tingly-image/ in the
// process working directory. It now belongs to the server layer so persistence
// is uniform across providers and rooted at the application config directory.
func (ph *ProtocolHandler) persistImageGeneration(ctx context.Context, req *openai.ImageGenerateParams, resp *openai.ImagesResponse) {
	var meta string
	if req != nil {
		meta = buildImagePersistMeta(imageMetaInfo{
			Prompt:  req.Prompt,
			Model:   string(req.Model),
			Size:    string(req.Size),
			Quality: string(req.Quality),
			Format:  string(req.OutputFormat),
			Style:   string(req.Style),
		})
	}
	ph.persistImages(ctx, resp, meta)
}

// persistImageEdit is the edit-surface counterpart of persistImageGeneration:
// same directory layout and best-effort semantics, with edit-shaped metadata.
func (ph *ProtocolHandler) persistImageEdit(ctx context.Context, req *openai.ImageEditParams, resp *openai.ImagesResponse) {
	var meta string
	if req != nil {
		meta = buildImagePersistMeta(imageMetaInfo{
			Prompt:    req.Prompt,
			Operation: "edit",
			Format:    string(req.OutputFormat),
			Model:     string(req.Model),
			Size:      string(req.Size),
			Quality:   string(req.Quality),
		})
	}
	ph.persistImages(ctx, resp, meta)
}

// imageMetaInfo carries the fields persisted alongside a generated or edited
// image. Generation- and edit-only fields (Style vs Operation) are
// simply left zero by the caller that doesn't have them.
type imageMetaInfo struct {
	Prompt    string
	Operation string
	Model     string
	Size      string
	Quality   string
	Format    string
	Style     string
}

// buildImagePersistMeta renders the sidecar .txt content saved next to a
// persisted image. Shared by the generation and edit surfaces so the two
// near-identical formats don't drift independently.
func buildImagePersistMeta(info imageMetaInfo) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Prompt: %s\n\n", info.Prompt)
	if info.Operation != "" {
		fmt.Fprintf(&b, "Operation: %s\n", info.Operation)
	}
	fmt.Fprintf(&b, "Model: %s\nSize: %s\nQuality: %s\n", info.Model, info.Size, info.Quality)
	if info.Format != "" {
		fmt.Fprintf(&b, "Format: %s\n", info.Format)
	}
	fmt.Fprintf(&b, "Timestamp: %s\n", time.Now().Format(time.RFC3339))
	if info.Style != "" {
		fmt.Fprintf(&b, "Style: %s\n", info.Style)
	}
	return b.String()
}

// persistImages writes each base64 image in resp (plus an optional metadata
// sidecar) under configDir/image/YYYY-MM/ (see internal/imagestore for the
// layout). Shared by the generation and edit surfaces. When ctx carries an
// imagestore.SavedSink (an in-process caller such as the Images MCP source),
// each image's saved path, or the reason it wasn't saved, is recorded there.
func (ph *ProtocolHandler) persistImages(ctx context.Context, resp *openai.ImagesResponse, promptMeta string) {
	if resp == nil || len(resp.Data) == 0 {
		return
	}
	sink := imagestore.SinkFrom(ctx)
	if sink != nil && sink.Source != "" && promptMeta != "" {
		promptMeta += "Source: " + sink.Source + "\n"
	}

	baseDir := ""
	if ph.deps.Config != nil {
		baseDir = ph.deps.Config.ConfigDir
	}
	if baseDir == "" {
		baseDir = constant.GetTinglyConfDir()
	}

	now := time.Now()
	monthDir := imagestore.MonthDir(constant.GetImageDir(baseDir), now)

	dirReady := false
	ensureDir := func() bool {
		if dirReady {
			return true
		}
		if err := os.MkdirAll(monthDir, 0700); err != nil {
			logrus.Errorf("[ImageGen] Failed to create image directory: %v", err)
			return false
		}
		dirReady = true
		return true
	}

	for i, img := range resp.Data {
		// Only base64-encoded images can be persisted locally; URL-based
		// responses (e.g. some DashScope/MiniMax modes) are skipped.
		if img.B64JSON == "" {
			sink.Failed(i, "the provider returned a URL, not image data")
			continue
		}
		if !ensureDir() {
			for j := i; j < len(resp.Data); j++ {
				sink.Failed(j, "could not create "+monthDir)
			}
			return
		}

		imageData, err := base64.StdEncoding.DecodeString(img.B64JSON)
		if err != nil {
			logrus.Errorf("[ImageGen] Failed to decode base64 image data: %v", err)
			sink.Failed(i, "invalid base64 image data")
			continue
		}

		// YYYYMMDD-HHMMSS-<hex>: one response's images share the second and
		// differ by the random part; the create is exclusive, so nothing is
		// ever overwritten.
		ext := imagegen.OutputExtension(imagegen.OutputMIME(imageData))
		if ext == "" {
			ext = ".png" // legacy providers without a recognised signature
		}
		f, stem, err := imagestore.CreateNew(monthDir, now, ext)
		if err != nil {
			logrus.Errorf("[ImageGen] Failed to create image file: %v", err)
			sink.Failed(i, err.Error())
			continue
		}
		imagePath := f.Name()
		_, err = f.Write(imageData)
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			logrus.Errorf("[ImageGen] Failed to write image file: %v", err)
			sink.Failed(i, err.Error())
			continue
		}

		logrus.Infof("[ImageGen] Saved image to: %s", imagePath)
		sink.Saved(i, imagePath)

		if promptMeta == "" {
			continue
		}

		promptPath := filepath.Join(monthDir, stem+".txt")
		if err := os.WriteFile(promptPath, []byte(promptMeta), 0600); err != nil {
			logrus.Errorf("[ImageGen] Failed to write prompt file: %v", err)
			continue
		}
	}
}
