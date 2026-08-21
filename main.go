package main

import (
	"encoding/json"
	"fmt"
	"io/ioutil"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"github.com/bytecodealliance/wasmtime-go/v9"
)

// ExecuteRequest defines the structure for the execution request
type ExecuteRequest struct {
	ModulePath   string `json:"modulePath"`
	FunctionName string `json:"functionName"`
	Input        string `json:"input"`
}

// ExecuteResponse defines the structure for the execution response
type ExecuteResponse struct {
	Result string `json:"result"`
	Error  string `json:"error,omitempty"`
}

var (
	// Wasmtime engine and store can be shared across multiple modules/instances
	// for efficiency, but modules and instances themselves are typically per-execution
	// for sandboxing and state isolation.
	engine *wasmtime.Engine
	store  *wasmtime.Store
	once   sync.Once
)

func initWasmtime() {
	once.Do(func() {
		engine = wasmtime.NewEngine()
		store = wasmtime.NewStore(engine)
		// No specific linker or host functions are added by default,
		// ensuring a minimal and secure environment.
		// For host interactions (e.g., file I/O, network),
		// a linker would be used to provide specific capabilities.
		// For this sandbox, we keep it isolated.
	})
}

func executeHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Only POST requests are accepted", http.StatusMethodNotAllowed)
		return
	}

	var req ExecuteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("Invalid request body: %v", err), http.StatusBadRequest)
		return
	}

	// Basic path validation to prevent directory traversal
	if filepath.IsAbs(req.ModulePath) || containsDotDot(req.ModulePath) {
		http.Error(w, "Invalid module path provided", http.StatusBadRequest)
		return
	}
	
	// Prepend a base directory to ensure modules are loaded from a controlled location
	// For this prototype, we assume modules are in the current directory or a subdirectory.
	safeModulePath := filepath.Join(".", req.ModulePath)

	log.Printf("Executing Wasm module: %s, function: %s, input: %s", safeModulePath, req.FunctionName, req.Input)

	resp := ExecuteResponse{}
	w.Header().Set("Content-Type", "application/json")

	// Load the Wasm module
	wasmBytes, err := ioutil.ReadFile(safeModulePath)
	if err != nil {
		resp.Error = fmt.Sprintf("Failed to read Wasm module: %v", err)
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(resp)
		return
	}

	module, err := wasmtime.NewModule(engine, wasmBytes)
	if err != nil {
		resp.Error = fmt.Sprintf("Failed to compile Wasm module: %v", err)
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(resp)
		return
	}

	// Create a new instance for each execution to ensure isolation
	// and prevent state leakage between agent runs.
	instance, err := wasmtime.NewInstance(store, module, []*wasmtime.Extern{})
	if err != nil {
		resp.Error = fmt.Sprintf("Failed to instantiate Wasm module: %v", err)
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(resp)
		return
	}

	// Get the function to call
	targetFunc := instance.GetFunc(store, req.FunctionName)
	if targetFunc == nil {
		resp.Error = fmt.Sprintf("Function '%s' not found in module", req.FunctionName)
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(resp)
		return
	}

	// Prepare input for the Wasm function
	// For simplicity, this prototype assumes functions that take a string and return a string.
	// Real-world scenarios might involve more complex serialization/deserialization.
	// We use the WASI preview1's memory allocation and string passing convention.

	// Allocate memory for the input string in Wasm's memory
	malloc := instance.GetFunc(store, "malloc")
	if malloc == nil {
		resp.Error = "Wasm module must export 'malloc' function"
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(resp)
		return
	}
	
	memory := instance.GetExport(store, "memory").Memory()
	if memory == nil {
		resp.Error = "Wasm module must export 'memory'"
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(resp)
		return
	}

	// Call malloc in Wasm to get a pointer for the input string
	inputBytes := []byte(req.Input)
	inputPtrVal, err := malloc.Call(store, len(inputBytes))
	if err != nil {
		resp.Error = fmt.Sprintf("Failed to call Wasm malloc: %v", err)
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(resp)
		return
	}
	inputPtr := inputPtrVal.(int32)

	// Write the input string into Wasm's memory
	memory.Write(store, inputPtr, inputBytes)

	// Call the target Wasm function
	// The function is expected to return a pointer and length for the result string
	resultPtrLenVal, err := targetFunc.Call(store, inputPtr, int32(len(inputBytes)))
	if err != nil {
		resp.Error = fmt.Sprintf("Failed to call Wasm function '%s': %v", req.FunctionName, err)
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(resp)
		return
	}

	// The result is typically a 64-bit value where the upper 32 bits are length and lower 32 bits are pointer
	// This depends on the ABI used (e.g., WASI string passing conventions).
	// For simplicity in this prototype with Rust's `wasm-bindgen` style, we assume a single `i64` return
	// that encodes ptr and len. A more robust solution would use an explicit ABI or host functions.
	// For now, let's assume the Rust function returns a combined u64: (ptr << 32) | len
	resultPtrLen := resultPtrLenVal.(int64)
	resultPtr := int32(resultPtrLen >> 32)
	resultLen := int32(resultPtrLen & 0xFFFFFFFF)

	// Read the result string from Wasm's memory
	resultBytes := make([]byte, resultLen)
	_, err = memory.Read(store, resultPtr, resultBytes)
	if err != nil {
		resp.Error = fmt.Sprintf("Failed to read result from Wasm memory: %v", err)
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(resp)
		return
	}

	resp.Result = string(resultBytes)
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(resp)
}

func containsDotDot(path string) bool {
	for _, part := range filepath.SplitList(path) {
		if part == ".." {
			return true
		}
	}
	return false
}

func main() {
	initWasmtime() // Initialize Wasmtime engine and store once

	http.HandleFunc("/execute", executeHandler)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	addr := fmt.Sprintf(":%s", port)

	log.Printf("Starting Wasm sandbox service on %s", addr)
	if err := http.ListenAndServe(addr, nil); err != nil {
		log.Fatalf("Failed to start server: %v", err)
	}
}
