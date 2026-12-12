package infer

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strings"

	"github.com/townsendmerino/goinfer/chat"
	"github.com/townsendmerino/goinfer/decoder"
	"github.com/townsendmerino/goinfer/tokenizer"
)

const QwenID = "qwen2.5-0.5b-instruct"
const qwenContext = 2048

func verifyQwen(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return err
	}
	if fmt.Sprintf("%x", h.Sum(nil)) != "ca59ca7f13d0e15a8cfa77bd17e65d24f6844b554a7b6c12e07a5f89ff76844e" {
		return errors.New("expected official Qwen2.5-0.5B-Instruct Q8_0 GGUF")
	}
	return nil
}

// CPU runs the pinned Qwen checkpoint without a native runtime.
// Close it after all requests have drained.
type CPU struct {
	model    *decoder.Model
	tok      *tokenizer.Tokenizer
	template *chat.Template
}

func OpenCPU(path string) (*CPU, error) {
	if err := verifyQwen(path); err != nil {
		return nil, err
	}
	tok, err := tokenizer.LoadGGUF(path)
	if err != nil {
		return nil, err
	}
	if reason := tok.PreTokenizerDecline(); reason != "" {
		return nil, fmt.Errorf("unsupported tokenizer: %s", reason)
	}
	template, err := chat.DetectFor(tok)
	if err != nil {
		return nil, err
	}
	model, err := decoder.Load(path, decoder.Options{Quant: "int8int8", DirectLoad: true})
	if err != nil {
		return nil, err
	}
	return &CPU{model, tok, template}, nil
}

func (m *CPU) Close() error          { return m.model.Close() }
func (m *CPU) Handler() http.Handler { return chatHandler(QwenID, 1, m.Chat) }

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ChatOptions struct {
	MaxTokens         int
	Temperature, TopP float64
	Seed              int64
}

func conversation(messages []Message) (string, []chat.Turn, error) {
	system := ""
	if len(messages) > 0 && messages[0].Role == "system" {
		system = messages[0].Content
		if system == "" {
			return "", nil, errors.New("expected nonempty system message")
		}
		messages = messages[1:]
	}
	if len(messages)%2 == 0 {
		return "", nil, errors.New("expected a conversation ending with a user message")
	}
	turns := make([]chat.Turn, len(messages))
	for i, msg := range messages {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		if msg.Role != role || msg.Content == "" {
			return "", nil, fmt.Errorf("expected nonempty %s message at turn %d", role, i+1)
		}
		turns[i] = chat.Turn{Role: role, Content: msg.Content}
	}
	return system, turns, nil
}

// Chat takes the complete history. emit receives decoded text as it becomes
// available. Returning an error stops generation before the request slot is released.
func (m *CPU) Chat(ctx context.Context, messages []Message, opt ChatOptions, emit func(string) error) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if opt.MaxTokens < 1 || opt.MaxTokens >= qwenContext {
		return Result{}, errors.New("max_tokens must be between 1 and 2047")
	}
	if math.IsNaN(opt.Temperature) || opt.Temperature < 0 || opt.Temperature > 2 || math.IsNaN(opt.TopP) || opt.TopP < 0 || opt.TopP > 1 {
		return Result{}, errors.New("temperature must be in [0,2] and top_p in [0,1]")
	}
	system, turns, err := conversation(messages)
	if err != nil {
		return Result{}, err
	}
	ids, err := m.tok.EncodeSegments(m.template.RenderSegments(system, turns), false)
	if err != nil {
		return Result{}, fmt.Errorf("%w: %v", errBackend, err)
	}
	if len(ids)+opt.MaxTokens > qwenContext {
		return Result{}, errors.New("conversation and generation exceed 2048 tokens")
	}
	params := decoder.SamplingParams{Temperature: opt.Temperature, TopP: opt.TopP, Seed: opt.Seed, StopIDs: m.template.StopIDs(m.tok)}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	tokens, gen := m.model.Generate(ctx, ids, opt.MaxTokens, params)
	stream := m.tok.NewStream()
	result := Result{PromptTokens: len(ids), FinishReason: "stop"}
	var text strings.Builder
	write := func(piece string) error {
		if piece == "" {
			return nil
		}
		piece = strings.ToValidUTF8(piece, "�")
		text.WriteString(piece)
		if emit != nil {
			return emit(piece)
		}
		return nil
	}
	for id := range tokens {
		// Drain the producer after a callback failure or client cancellation.
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			continue
		}
		result.CompletionTokens++
		var piece string
		piece, err = stream.Write(id)
		if err != nil {
			err = fmt.Errorf("%w: %v", errBackend, err)
		} else {
			err = write(piece)
		}
		if err != nil {
			cancel()
		}
	}
	if err != nil {
		return Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if err := gen.Err(); err != nil {
		return Result{}, fmt.Errorf("%w: %v", errBackend, err)
	}
	if err := write(stream.Flush()); err != nil {
		return Result{}, err
	}
	if result.CompletionTokens == opt.MaxTokens {
		result.FinishReason = "length"
	}
	result.Text = text.String()
	return result, nil
}
