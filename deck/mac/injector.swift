// djinn-injector — Mac side of the Djinn keystroke bridge (Phase 5).
//
// Listens on a TCP port for newline-delimited JSON intents from the deck daemon
// and posts real macOS keystrokes via CGEvent. See ../BRIDGE.md for the protocol.
//
// Build:  swiftc -O injector.swift -o djinn-injector
// Run:    ./djinn-injector --port 8790
// Test:   ./djinn-injector --selftest   (types a line into the frontmost app)
//
// Requires Accessibility permission (System Settings → Privacy & Security →
// Accessibility) for the process that posts events.

import Foundation
import CoreGraphics
import ApplicationServices
import Network

// MARK: - Key tables

// US-QWERTY virtual keycodes (kVK_*), enough for vibe-coding control + printable ASCII.
let namedKeys: [String: CGKeyCode] = [
    "Return": 0x24, "Enter": 0x24,
    "Tab": 0x30,
    "Space": 0x31,
    "Delete": 0x33, "Backspace": 0x33,
    "Escape": 0x35, "Esc": 0x35,
    "ForwardDelete": 0x75,
    "Left": 0x7B, "Right": 0x7C, "Down": 0x7D, "Up": 0x7E,
    "Home": 0x73, "End": 0x77, "PageUp": 0x74, "PageDown": 0x79,
    // printable keys (unshifted)
    "a": 0x00, "s": 0x01, "d": 0x02, "f": 0x03, "h": 0x04, "g": 0x05, "z": 0x06,
    "x": 0x07, "c": 0x08, "v": 0x09, "b": 0x0B, "q": 0x0C, "w": 0x0D, "e": 0x0E,
    "r": 0x0F, "y": 0x10, "t": 0x11, "1": 0x12, "2": 0x13, "3": 0x14, "4": 0x15,
    "6": 0x16, "5": 0x17, "=": 0x18, "9": 0x19, "7": 0x1A, "-": 0x1B, "8": 0x1C,
    "0": 0x1D, "]": 0x1E, "o": 0x1F, "u": 0x20, "[": 0x21, "i": 0x22, "p": 0x23,
    "l": 0x25, "j": 0x26, "'": 0x27, "k": 0x28, ";": 0x29, "\\": 0x2A, ",": 0x2B,
    "/": 0x2C, "n": 0x2D, "m": 0x2E, ".": 0x2F, "`": 0x32,
]

func flags(for mods: [String]) -> CGEventFlags {
    var f = CGEventFlags()
    for m in mods {
        switch m.lowercased() {
        case "cmd", "command", "meta": f.insert(.maskCommand)
        case "shift": f.insert(.maskShift)
        case "alt", "option", "opt": f.insert(.maskAlternate)
        case "ctrl", "control": f.insert(.maskControl)
        case "fn", "function": f.insert(.maskSecondaryFn)
        default: break
        }
    }
    return f
}

// MARK: - Injection

let eventSource = CGEventSource(stateID: .combinedSessionState)

func tapKey(_ keyCode: CGKeyCode, flags mods: CGEventFlags = []) {
    guard let down = CGEvent(keyboardEventSource: eventSource, virtualKey: keyCode, keyDown: true),
          let up = CGEvent(keyboardEventSource: eventSource, virtualKey: keyCode, keyDown: false)
    else { return }
    down.flags = mods
    up.flags = mods
    down.post(tap: .cghidEventTap)
    up.post(tap: .cghidEventTap)
}

// Type an arbitrary unicode string by attaching it to synthetic key events.
func typeText(_ s: String) {
    for ch in s {
        let str = String(ch)
        var utf16 = Array(str.utf16)
        guard let down = CGEvent(keyboardEventSource: eventSource, virtualKey: 0, keyDown: true),
              let up = CGEvent(keyboardEventSource: eventSource, virtualKey: 0, keyDown: false)
        else { continue }
        down.keyboardSetUnicodeString(stringLength: utf16.count, unicodeString: &utf16)
        up.keyboardSetUnicodeString(stringLength: utf16.count, unicodeString: &utf16)
        down.post(tap: .cghidEventTap)
        up.post(tap: .cghidEventTap)
    }
}

struct Intent: Decodable {
    let t: String
    let code: String?
    let s: String?
    let key: String?
    let mods: [String]?
}

func handle(_ line: String) {
    guard let data = line.data(using: .utf8),
          let intent = try? JSONDecoder().decode(Intent.self, from: data)
    else {
        FileHandle.standardError.write("drop: bad json: \(line)\n".data(using: .utf8)!)
        return
    }
    switch intent.t {
    case "key":
        if let name = intent.code, let kc = namedKeys[name] {
            tapKey(kc)
            log("key \(name)")
        } else if let name = intent.code, let ch = name.first, name.count == 1 {
            typeText(String(ch)); log("key(char) \(name)")
        } else {
            log("drop: unknown key \(intent.code ?? "nil")")
        }
    case "text":
        if let s = intent.s { typeText(s); log("text \"\(s)\"") }
    case "combo":
        let mods = flags(for: intent.mods ?? [])
        if let name = intent.key, let kc = namedKeys[name] {
            tapKey(kc, flags: mods)
            log("combo \(intent.mods ?? [])+\(name)")
        } else {
            log("drop: unknown combo key \(intent.key ?? "nil")")
        }
    case "ping":
        break
    default:
        log("drop: unknown type \(intent.t)")
    }
}

// MARK: - Logging

let logFmt = ISO8601DateFormatter()
func log(_ msg: String) {
    let ts = logFmt.string(from: Date())
    print("[\(ts)] \(msg)")
    fflush(stdout)
}

// MARK: - Accessibility gate

func ensureAccessibility(prompt: Bool) -> Bool {
    let key = kAXTrustedCheckOptionPrompt.takeUnretainedValue() as String
    let opts = [key: prompt] as CFDictionary
    return AXIsProcessTrustedWithOptions(opts)
}

// MARK: - TCP listener

final class Server {
    let port: NWEndpoint.Port
    var listener: NWListener?
    init(port: UInt16) { self.port = NWEndpoint.Port(rawValue: port)! }

    func start() {
        let params = NWParameters.tcp
        params.allowLocalEndpointReuse = true
        guard let l = try? NWListener(using: params, on: port) else {
            log("FATAL: cannot bind port \(port.rawValue)"); exit(1)
        }
        listener = l
        l.stateUpdateHandler = { st in
            switch st {
            case .ready: log("listening on 0.0.0.0:\(self.port.rawValue) — waiting for the deck")
            case .failed(let e): log("listener failed: \(e)"); exit(1)
            default: break
            }
        }
        l.newConnectionHandler = { [weak self] conn in self?.accept(conn) }
        l.start(queue: .main)
    }

    func accept(_ conn: NWConnection) {
        log("deck connected: \(conn.endpoint)")
        conn.start(queue: .main)
        var buffer = Data()
        func receive() {
            conn.receive(minimumIncompleteLength: 1, maximumLength: 65536) { data, _, isDone, err in
                if let data = data, !data.isEmpty {
                    buffer.append(data)
                    while let nl = buffer.firstIndex(of: 0x0A) {
                        let lineData = buffer.subdata(in: buffer.startIndex..<nl)
                        buffer.removeSubrange(buffer.startIndex...nl)
                        if let line = String(data: lineData, encoding: .utf8),
                           !line.trimmingCharacters(in: .whitespaces).isEmpty {
                            handle(line)
                        }
                    }
                }
                if let err = err { log("conn error: \(err)"); conn.cancel(); return }
                if isDone { log("deck disconnected"); conn.cancel(); return }
                receive()
            }
        }
        receive()
    }
}

// MARK: - main

let args = CommandLine.arguments
var port: UInt16 = 8790
var selftest = false
var i = 1
while i < args.count {
    switch args[i] {
    case "--port", "-p": i += 1; if i < args.count { port = UInt16(args[i]) ?? port }
    case "--selftest": selftest = true
    default: break
    }
    i += 1
}

if !ensureAccessibility(prompt: true) {
    log("Accessibility NOT granted. Approve this process in System Settings →")
    log("Privacy & Security → Accessibility, then relaunch. Keystrokes will be dropped until then.")
}

if selftest {
    log("selftest: typing into the frontmost app in 3s — click a TextEdit window now")
    Thread.sleep(forTimeInterval: 3)
    typeText("djinn bridge selftest ")
    tapKey(namedKeys["Return"]!)
    typeText("ok")
    log("selftest done")
    exit(0)
}

let server = Server(port: port)
server.start()
dispatchMain()
