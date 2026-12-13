package command

import (
	"context"
	"fmt"
	"os"

	"github.com/tingly-dev/tingly-box/internal/app"
	"github.com/tingly-dev/tingly-box/internal/client"
	"github.com/tingly-dev/tingly-box/internal/usecase"
)

type InferCmdKong struct {
	Connect InferConnectCmd `kong:"cmd,help='Connect an in-process model or a loopback worker'"`
}

type InferConnectCmd struct {
	Native  bool   `kong:"help='Probe TINGLY_INFER_MODEL in process and register OpenAI and Anthropic routes'"`
	Port    int    `kong:"default='18191',help='Loopback worker port'"`
	Model   string `kong:"required,help='Loaded model ID or auto for native mode'"`
	Alias   string `kong:"default='local-chat',help='Request model alias'"`
	Backend string `kong:"help='Require this backend at registration'"`
	Quant   string `kong:"help='Require this quantization profile at registration'"`
}

func (c *InferConnectCmd) Run(am *app.AppManager) error {
	spec := usecase.LocalInference{Port: c.Port, Model: c.Model, Alias: c.Alias, Backend: c.Backend, Quant: c.Quant}
	if c.Native {
		if c.Port != 18191 || c.Backend != "" || c.Quant != "" {
			return fmt.Errorf("native mode uses TINGLY_INFER_MODEL and TINGLY_INFER_LIB, omit worker flags")
		}
		model, err := client.ProbeNative(c.Model)
		if err != nil {
			return err
		}
		spec.Model = model
		if err := spec.RegisterNative(am.GetGlobalConfig()); err != nil {
			return err
		}
		fmt.Printf("Native OpenAI + Anthropic %s -> %s\n", c.Alias, model)
		return nil
	}
	status, err := spec.Connect(context.Background(), am.GetGlobalConfig(), os.Getenv("TINGLY_INFER_API_KEY"))
	if err != nil {
		return err
	}
	fmt.Printf("OpenAI %s -> %s (%s, %s)\n", c.Alias, c.Model, status.Backend, status.Quant)
	return nil
}
