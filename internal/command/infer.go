package command

import (
	"context"
	"fmt"
	"os"

	"github.com/tingly-dev/tingly-box/internal/app"
	"github.com/tingly-dev/tingly-box/internal/usecase"
)

type InferCmdKong struct {
	Connect InferConnectCmd `kong:"cmd,help='Probe a local worker and register an OpenAI route using TINGLY_INFER_API_KEY'"`
}

type InferConnectCmd struct {
	Port    int    `kong:"default='18191',help='Loopback worker port'"`
	Model   string `kong:"required,help='Loaded worker model ID'"`
	Alias   string `kong:"default='local-chat',help='OpenAI request model'"`
	Backend string `kong:"help='Require this backend at registration'"`
	Quant   string `kong:"help='Require this quantization profile at registration'"`
}

func (c *InferConnectCmd) Run(am *app.AppManager) error {
	spec := usecase.LocalInference{Port: c.Port, Model: c.Model, Alias: c.Alias, Backend: c.Backend, Quant: c.Quant}
	status, err := spec.Connect(context.Background(), am.GetGlobalConfig(), os.Getenv("TINGLY_INFER_API_KEY"))
	if err != nil {
		return err
	}
	fmt.Printf("OpenAI %s -> %s (%s, %s)\n", c.Alias, c.Model, status.Backend, status.Quant)
	return nil
}
