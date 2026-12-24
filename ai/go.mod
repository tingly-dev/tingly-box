module github.com/tingly-dev/tingly-box/ai

go 1.26.0

replace github.com/tingly-dev/tingly-box/internal/sqlite => ../internal/sqlite

require (
	github.com/golang-jwt/jwt/v5 v5.3.1
	github.com/google/uuid v1.6.0
	github.com/openai/openai-go/v4 v4.13.0
	github.com/sirupsen/logrus v1.10.2
	github.com/tingly-dev/tingly-box/internal/sqlite v0.0.0-00010101000000-000000000000
	golang.org/x/net v0.65.0
	gorm.io/gorm v1.31.2
)

require (
	github.com/ebitengine/purego v0.9.1 // indirect
	github.com/jinzhu/inflection v1.0.0 // indirect
	github.com/jinzhu/now v1.1.5 // indirect
	github.com/mattn/go-sqlite3 v1.14.47 // indirect
	github.com/tidwall/gjson v1.20.7 // indirect
	github.com/tidwall/match v1.2.0 // indirect
	github.com/tidwall/pretty v1.3.0 // indirect
	github.com/tidwall/sjson v1.2.7 // indirect
	github.com/tingly-dev/puresqlite v0.2.0 // indirect
	go.yaml.in/yaml/v3 v3.0.6 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/text v0.45.0 // indirect
	gorm.io/driver/sqlite v1.6.0 // indirect
)
