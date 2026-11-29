//go:build tools

// gomobile needs its bind package in this module to build the framework.
package wardcore

import _ "golang.org/x/mobile/bind"
