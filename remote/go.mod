module github.com/tingly-dev/tingly-box/remote

go 1.26.0

replace github.com/tingly-dev/tingly-box/imbot => ../imbot

replace github.com/tingly-dev/tingly-box/agentboot => ../agentboot

replace github.com/tingly-dev/tingly-box/sandbox => ../sandbox

require (
	github.com/sirupsen/logrus v1.10.2
	github.com/stretchr/testify v1.12.1
	github.com/tingly-dev/tingly-box/agentboot v0.0.0-00010101000000-000000000000
	github.com/tingly-dev/tingly-box/imbot v0.0.0-00010101000000-000000000000
)

require (
	github.com/bwmarrin/discordgo v0.29.0 // indirect
	github.com/go-telegram/bot v1.31.1 // indirect
	github.com/gogo/protobuf v1.3.2 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/gorilla/websocket v1.5.3 // indirect
	github.com/larksuite/oapi-sdk-go/v3 v3.14.0 // indirect
	github.com/mdp/qrterminal/v3 v3.2.1 // indirect
	github.com/open-dingtalk/dingtalk-stream-sdk-go v0.9.2-beta.1 // indirect
	github.com/slack-go/slack v0.36.0 // indirect
	github.com/tingly-dev/tingly-box/sandbox v0.0.0-00010101000000-000000000000 // indirect
	github.com/tingly-dev/weixin/v2 v2.4.14-0.20261219094416-0c0325d53d74 // indirect
	github.com/yuin/goldmark v1.8.7 // indirect
	go.yaml.in/yaml/v3 v3.0.6 // indirect
	golang.org/x/crypto v0.61.0 // indirect
	golang.org/x/net v0.65.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/term v0.49.0 // indirect
	rsc.io/qr v0.2.0 // indirect
)

replace github.com/anthropics/anthropic-sdk-go/v2 => ../libs/anthropic-sdk-go
