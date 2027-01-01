module github.com/tingly-dev/tingly-box/projects

go 1.26.10

replace github.com/tingly-dev/tingly-box/agentskills => ../agentskills

replace github.com/tingly-dev/tingly-box/swagger => ../swagger

replace github.com/tingly-dev/tingly-box/imbot => ../imbot

replace github.com/tingly-dev/tingly-box/mcphub => ../mcphub

replace github.com/tingly-dev/tingly-box/remote => ../remote

replace github.com/tingly-dev/tingly-box/sandbox => ../sandbox

require (
	github.com/anthropics/anthropic-sdk-go/v2 v2.24.0
	github.com/coder/websocket v1.8.17
	github.com/gin-gonic/gin v1.13.0
	github.com/google/jsonschema-go v0.4.4
	github.com/google/uuid v1.6.0
	github.com/modelcontextprotocol/go-sdk v1.9.1
	github.com/openai/openai-go/v4 v4.13.0
	github.com/robfig/cron/v3 v3.0.1
	github.com/sirupsen/logrus v1.10.2
	github.com/spf13/cobra v1.10.2
	github.com/stretchr/testify v1.12.1
	github.com/tingly-dev/agentboot v0.1.0
	github.com/tingly-dev/puresqlite v0.3.0
	github.com/tingly-dev/puresqlite/gorm/sqlite v0.3.0
	github.com/tingly-dev/tingly-box/agentskills v0.0.0-00010101000000-000000000000
	github.com/tingly-dev/tingly-box/mcphub v0.0.0-00010101000000-000000000000
	github.com/tingly-dev/tingly-box/remote v0.0.0-00010101000000-000000000000
	github.com/tingly-dev/tingly-box/sandbox v0.0.0-00010101000000-000000000000
	github.com/tingly-dev/tingly-box/swagger v0.0.0-00010101000000-000000000000
	go.yaml.in/yaml/v3 v3.0.6
	gorm.io/gorm v1.31.3-0.20260914162115-b3d3bf219f02
)

require (
	cloud.google.com/go/auth v0.24.8 // indirect
	cloud.google.com/go/compute/metadata v0.10.0 // indirect
	github.com/Azure/azure-sdk-for-go/sdk/azcore v1.24.1 // indirect
	github.com/Code-Hex/go-infinity-channel v1.0.0 // indirect
	github.com/Code-Hex/vz/v3 v3.8.0 // indirect
	github.com/aws/aws-sdk-go-v2 v1.51.5 // indirect
	github.com/aws/aws-sdk-go-v2/aws/protocol/eventstream v1.8.4 // indirect
	github.com/aws/aws-sdk-go-v2/config v1.34.6 // indirect
	github.com/aws/aws-sdk-go-v2/credentials v1.22.6 // indirect
	github.com/bahlo/generic-list-go v0.2.0 // indirect
	github.com/buger/jsonparser v1.8.0 // indirect
	github.com/bwmarrin/discordgo v0.29.0 // indirect
	github.com/bytedance/gopkg v0.2.0 // indirect
	github.com/bytedance/sonic v1.16.0 // indirect
	github.com/bytedance/sonic/loader v0.5.3 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/cloudwego/base64x v0.1.8 // indirect
	github.com/ebitengine/purego v0.11.3 // indirect
	github.com/gabriel-vasile/mimetype v1.4.17 // indirect
	github.com/gin-contrib/sse v1.2.1 // indirect
	github.com/go-logr/logr v1.4.4 // indirect
	github.com/go-logr/stdr v1.2.2 // indirect
	github.com/go-playground/locales v0.14.2 // indirect
	github.com/go-playground/universal-translator v0.18.2 // indirect
	github.com/go-playground/validator/v10 v10.30.6 // indirect
	github.com/go-telegram/bot v1.33.0 // indirect
	github.com/goccy/go-json v0.12.0 // indirect
	github.com/goccy/go-yaml v1.19.2 // indirect
	github.com/gogo/protobuf v1.3.2 // indirect
	github.com/golang-jwt/jwt/v5 v5.4.0 // indirect
	github.com/google/btree v1.1.3 // indirect
	github.com/gorilla/websocket v1.5.3 // indirect
	github.com/inconshreveable/mousetrap v1.1.0 // indirect
	github.com/invopop/jsonschema v0.14.0 // indirect
	github.com/jinzhu/inflection v1.0.0 // indirect
	github.com/jinzhu/now v1.1.5 // indirect
	github.com/json-iterator/go v1.1.12 // indirect
	github.com/klauspost/cpuid/v2 v2.4.2 // indirect
	github.com/larksuite/oapi-sdk-go/v3 v3.17.0 // indirect
	github.com/leodido/go-urn v1.5.0 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/mattn/go-sqlite3 v1.14.55 // indirect
	github.com/mdp/qrterminal/v3 v3.2.1 // indirect
	github.com/modern-go/concurrent v0.0.0-20180306012644-bacd9c7ef1dd // indirect
	github.com/modern-go/reflect2 v1.0.2 // indirect
	github.com/open-dingtalk/dingtalk-stream-sdk-go v0.9.2-beta.1 // indirect
	github.com/pb33f/go-yaml v0.1.0 // indirect
	github.com/pb33f/ordered-map/v2 v2.3.2 // indirect
	github.com/pelletier/go-toml/v2 v2.4.3 // indirect
	github.com/quic-go/qpack v0.6.0 // indirect
	github.com/quic-go/quic-go v0.67.0 // indirect
	github.com/segmentio/asm v1.2.1 // indirect
	github.com/segmentio/encoding v0.5.4 // indirect
	github.com/slack-go/slack v0.36.0 // indirect
	github.com/spf13/pflag v1.1.0 // indirect
	github.com/standard-webhooks/standard-webhooks/libraries v1.4.2 // indirect
	github.com/tidwall/gjson v1.22.3 // indirect
	github.com/tidwall/match v1.2.3 // indirect
	github.com/tidwall/pretty v1.4.0 // indirect
	github.com/tidwall/sjson v1.2.14 // indirect
	github.com/tingly-dev/tingly-box/imbot v0.0.0-00010101000000-000000000000 // indirect
	github.com/tingly-dev/weixin/v2 v2.4.16 // indirect
	github.com/twitchyliquid64/golang-asm v0.15.1 // indirect
	github.com/ugorji/go/codec v1.3.2 // indirect
	github.com/yosida95/uritemplate/v3 v3.0.2 // indirect
	github.com/yuin/goldmark v1.8.8 // indirect
	go.mongodb.org/mongo-driver/v2 v2.11.0 // indirect
	go.opentelemetry.io/auto/sdk v1.2.2 // indirect
	go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc v0.73.0 // indirect
	go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp v0.73.0 // indirect
	go.opentelemetry.io/otel v1.48.0 // indirect
	go.opentelemetry.io/otel/log v1.48.0 // indirect
	go.opentelemetry.io/otel/metric v1.48.0 // indirect
	go.opentelemetry.io/otel/sdk v1.48.0 // indirect
	go.opentelemetry.io/otel/trace v1.48.0 // indirect
	golang.org/x/arch v0.34.0 // indirect
	golang.org/x/crypto v0.62.0 // indirect
	golang.org/x/exp v0.0.0-20261221221335-b60be12c2001 // indirect
	golang.org/x/mod v0.44.0 // indirect
	golang.org/x/net v0.65.0 // indirect
	golang.org/x/oauth2 v0.38.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/term v0.49.0 // indirect
	golang.org/x/text v0.45.0 // indirect
	golang.org/x/time v0.16.0 // indirect
	google.golang.org/api v0.319.0 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20261221170044-6871568f69e5 // indirect
	google.golang.org/protobuf v1.36.12 // indirect
	gorm.io/driver/sqlite v1.6.0 // indirect
	gvisor.dev/gvisor v0.0.0-20260413194555-9680d69bf798 // indirect
	rsc.io/qr v0.2.0 // indirect
)
