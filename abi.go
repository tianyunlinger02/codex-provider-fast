package main

/*
#include "bridge.h"
#include <stdlib.h>
*/
import "C"

import (
	"errors"
	"unsafe"
)

const maxRPCBytes = 64 << 20

//export goPluginCall
func goPluginCall(method *C.char, request *C.uint8_t, requestLen C.size_t, out *C.cliproxy_buffer) (status C.int) {
	if method == nil || out == nil {
		return 1
	}
	out.ptr = nil
	out.len = 0
	defer func() {
		if recover() != nil {
			status = 1
		}
	}()
	if uint64(requestLen) > maxRPCBytes || (request == nil && requestLen != 0) {
		return 1
	}
	var raw []byte
	if requestLen != 0 {
		raw = C.GoBytes(unsafe.Pointer(request), C.int(requestLen))
	}
	response, err := dispatch(C.GoString(method), raw)
	if err != nil || len(response) == 0 || len(response) > maxRPCBytes {
		return 1
	}
	out.ptr = C.CBytes(response)
	if out.ptr == nil {
		return 1
	}
	out.len = C.size_t(len(response))
	return 0
}

//export goPluginShutdown
func goPluginShutdown() {
	clearRequests()
}

func hostCall(method string, request []byte) ([]byte, error) {
	if len(request) > maxRPCBytes {
		return nil, errors.New("host request exceeds limit")
	}
	cMethod := C.CString(method)
	defer C.free(unsafe.Pointer(cMethod))
	var cRequest unsafe.Pointer
	if len(request) > 0 {
		cRequest = C.CBytes(request)
		if cRequest == nil {
			return nil, errors.New("host request allocation failed")
		}
		defer C.free(cRequest)
	}
	var out C.cliproxy_buffer
	status := C.bridge_host_call(cMethod, (*C.uint8_t)(cRequest), C.size_t(len(request)), &out)
	defer C.bridge_host_free(out.ptr, out.len)
	if uint64(out.len) > maxRPCBytes || (out.ptr == nil && out.len != 0) {
		return nil, errors.New("host response exceeds limit or is invalid")
	}
	if status != 0 {
		return nil, errors.New("host callback failed")
	}
	if out.len == 0 {
		return nil, nil
	}
	return C.GoBytes(out.ptr, C.int(out.len)), nil
}

func main() {}
