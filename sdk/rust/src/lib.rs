//! For writing CoreLight plugins in Rust. A plugin is a library that is built to WebAssembly and runs inside the server:
//!
//! ```ignore
//! use corelight::*;
//!
//! struct Hello;
//!
//! impl Plugin for Hello {
//!     fn enable(&self) -> Result {
//!         on_player_join(|e| e.player.message(&format!("Hello, {}", e.player.name()?)))
//!     }
//! }
//!
//! corelight::plugin!(Hello);
//! ```
//!
//! The guide is in docs/api of the server's source.

mod api;
mod wire;

pub use api::*;

use std::cell::RefCell;
use std::collections::HashMap;
use std::fmt;
use std::rc::Rc;
use wire::{Reader, Writer};

/// What most functions return. `Result` alone is for those that return nothing.
pub type Result<T = (), E = Error> = std::result::Result<T, E>;

/// What went wrong. All errors of the standard library become one with `?`.
pub struct Error {
    message: String,
}

impl Error {
    /// Makes an error; see also [`bail!`].
    pub fn new(message: impl Into<String>) -> Self {
        Error { message: message.into() }
    }

    /// For commands that were used wrongly: the sender sees how it's done.
    pub fn usage() -> Self {
        Error::new("\0usage")
    }

    /// What went wrong, as text.
    pub fn message(&self) -> &str {
        &self.message
    }
}

impl fmt::Display for Error {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        f.write_str(&self.message)
    }
}

impl fmt::Debug for Error {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        f.write_str(&self.message)
    }
}

impl<E: std::error::Error> From<E> for Error {
    fn from(e: E) -> Self {
        Error::new(e.to_string())
    }
}

/// Returns an error with a text that is written as for `format!`.
#[macro_export]
macro_rules! bail {
    ($($text:tt)*) => { return Err($crate::Error::new(format!($($text)*))) };
}

/// Writes a line to the server's log. It's written as for `format!`.
#[macro_export]
macro_rules! log {
    ($($text:tt)*) => { $crate::Server::log($crate::LogLevel::Info, &format!($($text)*)) };
}

/// A plugin. Its state must be in cells, because the server can call it while it's calling the server.
pub trait Plugin {
    /// Is called before the server starts. Only here custom items, custom blocks and resource packs can be added. There are no
    /// worlds and players yet.
    fn load(&self) -> Result {
        Ok(())
    }

    /// Starts the plugin. If it returns an error, the plugin stays off.
    fn enable(&self) -> Result {
        Ok(())
    }

    /// Is called when the server stops. What was made with the API ends by itself.
    fn disable(&self) -> Result {
        Ok(())
    }
}

/// Tells the server which [`Plugin`] this is. It's needed exactly once. The value is made once, when the server loads the plugin.
#[macro_export]
macro_rules! plugin {
    ($plugin:expr) => {
        ::std::thread_local! {
            static __PLUGIN: ::std::rc::Rc<dyn $crate::Plugin> = ::std::rc::Rc::new($plugin);
        }

        #[no_mangle]
        pub extern "C" fn corelight_v1_buffer(size: u32) -> u32 {
            $crate::__buffer(size)
        }

        #[no_mangle]
        pub extern "C" fn corelight_v1_dispatch(kind: u32, id: u32, length: u32) -> u64 {
            $crate::__dispatch(&*__PLUGIN.with(|p| p.clone()), kind, id, length)
        }
    };
}

/// When a handler gets an event.
#[derive(Clone, Copy, Debug)]
pub struct Listen {
    /// The place in the order of all plugins.
    pub priority: Priority,
    /// Whether it also wants the events that others have cancelled.
    pub cancelled: bool,
}

impl Default for Listen {
    fn default() -> Self {
        Listen { priority: Priority::Normal, cancelled: false }
    }
}

// ---- small things that make life easier

impl Sender {
    /// The player's name, or CONSOLE.
    pub fn name(&self) -> Result<String> {
        self.player().map_or(Ok("CONSOLE".into()), |p| p.name())
    }

    /// The player, if it isn't the console.
    pub fn player(&self) -> Option<Player> {
        Some(self.player).filter(|p| p.0 != 0)
    }

    /// Answers the sender.
    pub fn message(&self, text: &str) -> Result {
        match self.player() {
            Some(p) => p.message(text),
            None => Server::console_message(text),
        }
    }

    /// Is always true for the console.
    pub fn has_permission(&self, name: &str) -> Result<bool> {
        self.player().map_or(Ok(true), |p| p.has_permission(name))
    }
}

impl std::ops::Add for Vec3 {
    type Output = Vec3;
    fn add(self, o: Vec3) -> Vec3 {
        Vec3 { x: self.x + o.x, y: self.y + o.y, z: self.z + o.z }
    }
}

impl std::ops::Sub for Vec3 {
    type Output = Vec3;
    fn sub(self, o: Vec3) -> Vec3 {
        Vec3 { x: self.x - o.x, y: self.y - o.y, z: self.z - o.z }
    }
}

impl std::ops::Mul<f64> for Vec3 {
    type Output = Vec3;
    fn mul(self, f: f64) -> Vec3 {
        Vec3 { x: self.x * f, y: self.y * f, z: self.z * f }
    }
}

impl Vec3 {
    /// The block in which the point is.
    pub fn block(self) -> BlockPos {
        BlockPos { x: self.x.floor() as i64, y: self.y.floor() as i64, z: self.z.floor() as i64 }
    }
}

impl BlockPos {
    /// The position, moved.
    pub fn offset(self, x: i64, y: i64, z: i64) -> BlockPos {
        BlockPos { x: self.x + x, y: self.y + y, z: self.z + z }
    }

    /// The point in the middle of the block's floor.
    pub fn middle(self) -> Vec3 {
        Vec3 { x: self.x as f64 + 0.5, y: self.y as f64, z: self.z as f64 + 0.5 }
    }
}

impl Item {
    /// Whether there's no item.
    pub fn is_empty(&self) -> bool {
        self.count <= 0 || self.name.is_empty()
    }

    /// What a plugin has written on the item under a key.
    pub fn tag(&self, key: &str) -> Option<&str> {
        self.tags.iter().find(|t| t.key == key).map(|t| t.value.as_str())
    }

    /// The item with something written on it.
    pub fn with_tag(mut self, key: &str, value: &str) -> Item {
        self.tags.retain(|t| t.key != key);
        self.tags.push(Tag { key: key.into(), value: value.into() });
        self
    }
}

impl FormField {
    /// A text.
    pub fn label(text: &str) -> FormField {
        FormField { kind: FieldKind::Label, text: text.into(), ..Default::default() }
    }

    /// A field for text.
    pub fn input(text: &str, hint: &str, value: &str) -> FormField {
        FormField { kind: FieldKind::Input, text: text.into(), hint: hint.into(), default_text: value.into(), ..Default::default() }
    }

    /// A switch.
    pub fn toggle(text: &str, on: bool) -> FormField {
        FormField { kind: FieldKind::Toggle, text: text.into(), default_on: on, ..Default::default() }
    }

    /// Chooses a number.
    pub fn slider(text: &str, min: f64, max: f64, step: f64, value: f64) -> FormField {
        FormField { kind: FieldKind::Slider, text: text.into(), min, max, step, default_number: value, ..Default::default() }
    }

    /// Chooses from a list.
    pub fn dropdown(text: &str, options: &[&str], chosen: i64) -> FormField {
        let options = options.iter().map(|o| o.to_string()).collect();
        FormField { kind: FieldKind::Dropdown, text: text.into(), options, default_option: chosen, ..Default::default() }
    }
}

// ---- what the server calls

type Many = Rc<dyn Fn(&mut Reader, &mut Writer) -> Result>;
type Once = Box<dyn FnOnce(&mut Reader, &mut Writer) -> Result>;

enum Callback {
    Many(Many),
    Once(Once),
}

#[derive(Default)]
struct Registry {
    callbacks: HashMap<u32, Callback>,
    last: u32,
    buffer: Vec<u8>,
    answer: Vec<u8>,
    started: bool,
}

thread_local! {
    static REGISTRY: RefCell<Registry> = RefCell::default();
}

fn with<T>(f: impl FnOnce(&mut Registry) -> T) -> T {
    REGISTRY.with(|r| f(&mut r.borrow_mut()))
}

impl Writer {
    pub(crate) fn callback(&mut self, f: impl Fn(&mut Reader, &mut Writer) -> Result + 'static) {
        self.register(Callback::Many(Rc::new(f)));
    }

    pub(crate) fn callback_once(&mut self, f: impl FnOnce(&mut Reader, &mut Writer) -> Result + 'static) {
        self.register(Callback::Once(Box::new(f)));
    }

    fn register(&mut self, c: Callback) {
        let id = with(|r| {
            r.last += 1;
            r.callbacks.insert(r.last, c);
            r.last
        });
        self.int(id as i64);
    }
}

#[doc(hidden)]
pub fn __buffer(size: u32) -> u32 {
    with(|r| {
        r.buffer = vec![0; size as usize];
        r.buffer.as_ptr() as u32
    })
}

const LOAD: u32 = 0;
const ENABLE: u32 = 1;
const DISABLE: u32 = 2;
const CALLBACK: u32 = 3;
const FORGET: u32 = 4;

#[doc(hidden)]
pub fn __dispatch(plugin: &dyn Plugin, kind: u32, id: u32, length: u32) -> u64 {
    if with(|r| !std::mem::replace(&mut r.started, true)) {
        std::panic::set_hook(Box::new(|p| {
            let _ = Server::log(LogLevel::Error, &p.to_string());
        }));
    }
    let mut w = Writer::default();
    match kind {
        LOAD => w.error(plugin.load()),
        ENABLE => w.error(plugin.enable()),
        DISABLE => w.error(plugin.disable()),
        FORGET => drop(with(|r| r.callbacks.remove(&id))),
        CALLBACK => {
            // Calls on top of this one use the same buffer, so the message is taken out of it.
            let message = with(|r| r.buffer[..length as usize].to_vec());
            let mut r = Reader::new(&message);
            enum Found {
                Many(Many),
                Once(Once),
                None,
            }
            let found = with(|r| match r.callbacks.get(&id) {
                Some(Callback::Many(f)) => Found::Many(f.clone()),
                Some(Callback::Once(_)) => match r.callbacks.remove(&id) {
                    Some(Callback::Once(f)) => Found::Once(f),
                    _ => Found::None,
                },
                None => Found::None,
            });
            let result = match found {
                Found::Many(f) => f(&mut r, &mut w),
                Found::Once(f) => f(&mut r, &mut w),
                Found::None => Ok(()),
            };
            if let Err(e) = result {
                let _ = Server::log(LogLevel::Error, &format!("a handler has failed: {e}"));
                return 0; // as if there was no handler
            }
        }
        _ => {}
    }
    if w.b.is_empty() {
        return 0;
    }
    with(|r| {
        r.answer = w.b; // the server reads it after the call
        (r.answer.as_ptr() as u64) << 32 | r.answer.len() as u64
    })
}
