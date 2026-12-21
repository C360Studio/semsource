// Declarations Rust keeps apart under one name, and twins it does not.
struct P;
impl std::fmt::Display for P { fn fmt(&self) {} }
impl std::fmt::Debug for P { fn fmt(&self) {} }
impl From<u8> for P { fn from(_: u8) -> P { P } }
impl From<u16> for P { fn from(_: u16) -> P { P } }
impl P { fn a() {} }
impl P { fn b() {} }
#[cfg(unix)]
fn open() {}
#[cfg(not(unix))]
fn open() {}
mod one { pub fn open() {} }
mod open { pub fn one() {} }
