// Package main is the in-process Flutter binding. The caller owns each handle
// until the event stream ends, and frees returned strings with SynlinkFree.
package main

/*
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
*/
import "C"

import (
	"context"
	"encoding/json"
	"errors"
	"runtime/cgo"
	"unsafe"

	"github.com/skip2/go-qrcode"

	"synlink/internal/app"
	"synlink/internal/login"
	"synlink/internal/profiles"
)

type session struct {
	cancel  context.CancelFunc
	events  chan any
	replies chan login.Reply
}

// Send a stable reason so Flutter can translate the error in the current language.
func failureCode(err error) string {
	switch {
	case errors.Is(err, app.ErrProxyListen):
		return "proxy"
	case errors.Is(err, app.ErrDisconnected):
		return "disconnected"
	case errors.Is(err, login.ErrUntrustedGateway):
		return "untrustedGateway"
	case errors.Is(err, login.ErrGatewayTimeout):
		return "timeout"
	case errors.Is(err, login.ErrClientCertificate):
		return "clientCertificate"
	case errors.Is(err, login.ErrNoSignInMethod):
		return "noSignInMethod"
	default:
		return "connection"
	}
}

func (s *session) run(ctx context.Context, config app.Config) {
	defer close(s.events)
	defer s.cancel()
	send := func(event any) {
		select {
		case s.events <- event:
		case <-ctx.Done():
		}
	}
	prompt := func(r login.Request) (login.Reply, error) {
		send(r)
		select {
		case answer := <-s.replies:
			return answer, nil
		case <-ctx.Done():
			return login.Reply{}, ctx.Err()
		}
	}
	ready := func(r app.Ready) {
		e := r.Endpoints
		event := map[string]any{"kind": "connected", "endpoints": e}
		if r.Session != nil {
			event["session"] = r.Session
		}
		if e.Link != "" {
			if png, err := qrcode.Encode(e.Link, qrcode.Medium, 512); err == nil {
				event["qr"] = png
			}
		}
		send(event)
	}
	if err := app.Run(ctx, config, prompt, ready); err != nil && ctx.Err() == nil {
		send(map[string]string{"kind": "error", "code": failureCode(err)})
	}
}

func encode(v any) *C.char {
	data, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	defer clear(data)
	out := (*C.char)(C.malloc(C.size_t(len(data) + 1)))
	buf := unsafe.Slice((*byte)(unsafe.Pointer(out)), len(data)+1)
	copy(buf, data)
	buf[len(data)] = 0
	return out
}

//export SynlinkStart
func SynlinkStart(options *C.char) C.uintptr_t {
	var config app.Config
	if json.Unmarshal([]byte(C.GoString(options)), &config) != nil {
		return 0
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &session{cancel: cancel, events: make(chan any, 1), replies: make(chan login.Reply, 1)}
	go s.run(ctx, config)
	return C.uintptr_t(cgo.NewHandle(s))
}

// SynlinkNext blocks only the Dart worker isolate. No polling or native
// callbacks into a possibly detached Flutter engine are required.
//
//export SynlinkNext
func SynlinkNext(handle C.uintptr_t) *C.char {
	s := cgo.Handle(handle).Value().(*session)
	if event, ok := <-s.events; ok {
		return encode(event)
	}
	return nil
}

//export SynlinkReply
func SynlinkReply(handle C.uintptr_t, data *C.char) {
	s := cgo.Handle(handle).Value().(*session)
	var reply login.Reply
	// Decode directly from the temporary buffer. Dart clears it on return.
	if data == nil || json.Unmarshal(unsafe.Slice((*byte)(unsafe.Pointer(data)), C.strlen(data)), &reply) != nil {
		s.cancel()
		return
	}
	select {
	case s.replies <- reply:
	default:
		s.cancel()
	}
}

//export SynlinkStop
func SynlinkStop(handle C.uintptr_t) {
	cgo.Handle(handle).Value().(*session).cancel()
}

//export SynlinkRelease
func SynlinkRelease(handle C.uintptr_t) {
	cgo.Handle(handle).Delete()
}

//export SynlinkProfiles
func SynlinkProfiles(server *C.char) *C.char {
	host := C.GoString(server)
	if !app.ValidHost(host) {
		return nil
	}
	files, err := profiles.Render(host)
	if err != nil {
		return nil
	}
	return encode(files)
}

//export SynlinkFree
func SynlinkFree(data *C.char) {
	if data == nil {
		return
	}
	clear(unsafe.Slice((*byte)(unsafe.Pointer(data)), C.strlen(data)))
	C.free(unsafe.Pointer(data))
}

func main() {}
