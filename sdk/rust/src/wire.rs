//! Numbers have 8 bytes, the lowest first; texts and lists begin with their length in 4 bytes. docs/api/abi.md has the details.

use crate::{Error, Result};
use std::cell::RefCell;

#[derive(Default)]
pub struct Writer {
    pub b: Vec<u8>,
}

#[allow(dead_code)]
impl Writer {
    pub fn int(&mut self, v: i64) {
        self.b.extend_from_slice(&v.to_le_bytes());
    }

    pub fn float(&mut self, v: f64) {
        self.b.extend_from_slice(&v.to_le_bytes());
    }

    pub fn bool(&mut self, v: bool) {
        self.b.push(v as u8);
    }

    fn length(&mut self, n: usize) {
        self.b.extend_from_slice(&(n as u32).to_le_bytes());
    }

    pub fn str(&mut self, v: &str) {
        self.bytes(v.as_bytes());
    }

    pub fn bytes(&mut self, v: &[u8]) {
        self.length(v.len());
        self.b.extend_from_slice(v);
    }

    pub fn list<T>(&mut self, list: &[T], f: impl Fn(&mut Self, &T)) {
        self.length(list.len());
        for v in list {
            f(self, v);
        }
    }

    pub fn optional<T>(&mut self, v: &Option<T>, f: impl Fn(&mut Self, &T)) {
        self.bool(v.is_some());
        if let Some(v) = v {
            f(self, v);
        }
    }

    pub fn error(&mut self, v: Result) {
        self.bool(v.is_err());
        if let Err(e) = v {
            self.str(e.message());
        }
    }

    /// Leaves room for the length of a record.
    pub fn begin(&mut self) -> usize {
        self.length(0);
        self.b.len()
    }

    pub fn end(&mut self, at: usize) {
        let n = (self.b.len() - at) as u32;
        self.b[at - 4..at].copy_from_slice(&n.to_le_bytes());
    }
}

pub struct Reader<'a> {
    b: &'a [u8],
}

#[allow(dead_code)]
impl<'a> Reader<'a> {
    pub fn new(b: &'a [u8]) -> Self {
        Reader { b }
    }

    fn take(&mut self, n: usize) -> Result<&'a [u8]> {
        if n > self.b.len() {
            return Err(Error::new("the server's message is too short; is the SDK the right one?"));
        }
        let (out, rest) = self.b.split_at(n);
        self.b = rest;
        Ok(out)
    }

    pub fn int(&mut self) -> Result<i64> {
        Ok(i64::from_le_bytes(self.take(8)?.try_into()?))
    }

    pub fn float(&mut self) -> Result<f64> {
        Ok(f64::from_le_bytes(self.take(8)?.try_into()?))
    }

    pub fn bool(&mut self) -> Result<bool> {
        Ok(self.take(1)?[0] != 0)
    }

    fn length(&mut self) -> Result<usize> {
        Ok(u32::from_le_bytes(self.take(4)?.try_into()?) as usize)
    }

    pub fn str(&mut self) -> Result<String> {
        Ok(String::from_utf8_lossy(&self.bytes()?).into_owned())
    }

    pub fn bytes(&mut self) -> Result<Vec<u8>> {
        let n = self.length()?;
        Ok(self.take(n)?.to_vec())
    }

    pub fn list<T>(&mut self, f: impl Fn(&mut Self) -> Result<T>) -> Result<Vec<T>> {
        let n = self.length()?;
        let mut out = Vec::with_capacity(n.min(self.b.len()));
        for _ in 0..n {
            out.push(f(self)?);
        }
        Ok(out)
    }

    pub fn optional<T>(&mut self, f: impl Fn(&mut Self) -> Result<T>) -> Result<Option<T>> {
        Ok(if self.bool()? { Some(f(self)?) } else { None })
    }

    pub fn left(&self) -> usize {
        self.b.len()
    }

    /// Returns how much is left after the record that comes now. The server may be newer and send more than the SDK knows.
    pub fn begin(&mut self) -> Result<usize> {
        let n = self.length()?;
        self.b.len().checked_sub(n).ok_or_else(|| Error::new("the server's message is too short"))
    }

    pub fn more(&self, end: usize) -> bool {
        self.b.len() > end
    }

    pub fn end(&mut self, end: usize) -> Result {
        let n = self.b.len().saturating_sub(end);
        self.take(n)?;
        Ok(())
    }
}

pub type HostFunction = unsafe extern "C" fn(*const u8, u32, *mut u8, u32) -> i32;

#[link(wasm_import_module = "corelight_v1")]
extern "C" {
    fn result(to: *mut u8, length: u32);
}

thread_local! {
    static SPARE: RefCell<(Vec<u8>, Vec<u8>)> = RefCell::default();
}

/// Calls a function of the server.
pub fn call<T>(f: HostFunction, args: impl FnOnce(&mut Writer), read: impl FnOnce(&mut Reader) -> Result<T>) -> Result<T> {
    let (mut b, mut out) = SPARE.take(); // empty if there's a call below this one
    b.clear();
    let mut w = Writer { b };
    args(&mut w);
    if out.len() < 1024 {
        out.resize(1024, 0);
    }
    let n = unsafe { f(w.b.as_ptr(), w.b.len() as u32, out.as_mut_ptr(), out.len() as u32) };
    let (failed, n) = if n < 0 { (true, (-1 - n) as usize) } else { (false, n as usize) };
    if n > out.len() {
        out.resize(n, 0);
        unsafe { result(out.as_mut_ptr(), n as u32) };
    }
    let answer = if failed {
        Err(Error::new(String::from_utf8_lossy(&out[..n]).into_owned()))
    } else {
        read(&mut Reader::new(&out[..n]))
    };
    if w.b.capacity() + out.capacity() < 1 << 20 {
        SPARE.replace((w.b, out));
    }
    answer
}
