// Rust allocates from the C library's malloc, the one QuickJS uses, so the
// runtime has one heap. Built for wasm32-unknown-unknown, Rust's std would
// otherwise bring its own allocator, and the heap headroom the snapshot
// reserves would belong to only one of the two.

use std::alloc::{GlobalAlloc, Layout};

unsafe extern "C" {
    fn malloc(size: usize) -> *mut u8;
    fn aligned_alloc(alignment: usize, size: usize) -> *mut u8;
    fn realloc(ptr: *mut u8, size: usize) -> *mut u8;
    fn free(ptr: *mut u8);
}

// The alignment malloc gives on wasm32, as Rust's std assumes it.
const MALLOC_ALIGN: usize = 8;

pub struct LibcAlloc;

// malloc_fits is whether malloc's own alignment is enough for layout.
fn malloc_fits(layout: Layout) -> bool {
    layout.align() <= MALLOC_ALIGN && layout.align() <= layout.size()
}

unsafe impl GlobalAlloc for LibcAlloc {
    unsafe fn alloc(&self, layout: Layout) -> *mut u8 {
        unsafe {
            if malloc_fits(layout) {
                malloc(layout.size())
            } else {
                aligned_alloc(layout.align(), layout.size())
            }
        }
    }

    unsafe fn dealloc(&self, ptr: *mut u8, _layout: Layout) {
        unsafe { free(ptr) }
    }

    unsafe fn realloc(&self, ptr: *mut u8, layout: Layout, new_size: usize) -> *mut u8 {
        unsafe {
            if layout.align() <= MALLOC_ALIGN && layout.align() <= new_size {
                return realloc(ptr, new_size);
            }
            let new = aligned_alloc(layout.align(), new_size);
            if !new.is_null() {
                std::ptr::copy_nonoverlapping(ptr, new, layout.size().min(new_size));
                free(ptr);
            }
            new
        }
    }
}
