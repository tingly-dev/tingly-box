//go:build cuda && linux

package infer

import _ "github.com/townsendmerino/goinfer/backend/cuda" // register the opt-in decoder backend
