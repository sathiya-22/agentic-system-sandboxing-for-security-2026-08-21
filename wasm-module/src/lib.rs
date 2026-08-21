// This module provides a simple Wasm function to demonstrate sandboxed execution.
// It takes a string, processes it, and returns a new string.
//
// To compile to Wasm (requires Rust and wasm32-wasi target):
// rustup target add wasm32-wasi
// cargo build --target wasm32-wasi --release
//
// The output will be at `target/wasm32-wasi/release/agent_sandbox_module.wasm`

use std::slice;
use std::ffi::{CStr, CString};
use std::os::raw::c_char;

// Export a `malloc` function for the host to allocate memory in Wasm's heap.
// This is a common pattern for passing strings and other data into Wasm.
#[no_mangle]
pub extern "C" fn malloc(size: usize) -> *mut u8 {
    let layout = std::alloc::Layout::array::<u8>(size).unwrap();
    unsafe { std::alloc::alloc(layout) }
}

// Export a `free` function, though often not strictly necessary for simple
// request/response patterns where the Wasm memory is discarded after execution.
#[no_mangle]
pub extern "C" fn free(ptr: *mut u8, size: usize) {
    let layout = std::alloc::Layout::array::<u8>(size).unwrap();
    unsafe { std::alloc::dealloc(ptr, layout); }
}

/// A simple function that takes a string pointer and length, processes it,
/// and returns a new string pointer and length.
///
/// The input string is expected to be UTF-8.
/// The returned value is a u64, where the upper 32 bits are the pointer
/// to the start of the string, and the lower 32 bits are the length.
#[no_mangle]
pub extern "C" fn process_input(ptr: *mut c_char, len: usize) -> u64 {
    // Convert the C-style pointer and length back into a Rust string slice
    let input_slice = unsafe {
        assert!(!ptr.is_null());
        slice::from_raw_parts(ptr as *const u8, len)
    };
    let input_str = std::str::from_utf8(input_slice).unwrap();

    // Perform some "agentic" processing (e.g., uppercase and append)
    let processed_str = format!("Processed: {} (from WASM)", input_str.to_uppercase());

    // Convert the processed string into a CString for returning
    let c_string = CString::new(processed_str).unwrap();
    let c_string_ptr = c_string.as_ptr();
    let c_string_len = c_string.as_bytes().len();

    // Prevent the CString from being deallocated when it goes out of scope
    // The host (Go service) is responsible for freeing this memory if needed,
    // or the Wasm instance can be discarded.
    std::mem::forget(c_string);

    // Encode pointer and length into a single u64
    ((c_string_ptr as u64) << 32) | (c_string_len as u64)
}

// Memory is automatically exported by `cdylib` crate type when functions
// like `malloc` are present, which interact with the heap.
// This allows the host to read/write to the Wasm instance's memory.
// The `wasmtime-go` library will automatically find and use this exported memory.
