#ifndef XELION_PATCH_ULTRALIGHT_IPC_H
#define XELION_PATCH_ULTRALIGHT_IPC_H

#include <stdint.h>

// Shared IPC contract between:
//   - tools/client-patch/patch_ultralight.c (Win32 x86 inside Fiesta.bin)
//   - tools/ultralight-host/main.c          (Win64 x64 out-of-process Ultralight host)
//
// All structs are explicitly packed with fixed-width integer types so layout is
// 100% identical across x86 and x64 ABIs.

#define XELION_UI_FB_MAGIC          0x58554946u /* 'XUIF' */
#define XELION_UI_IPC_VERSION       1u
#define XELION_UI_MAX_PAYLOAD_BYTES (256u * 1024u)

// Object naming templates (formatted with game PID and generation):
//   Shared Memory: "Local\\XelionUI_FB_%lu_%u"
//   Named Pipe:    "\\\\.\\pipe\\XelionUI_IPC_%lu"
#define XELION_UI_FB_NAME_FMT       "Local\\XelionUI_FB_%lu_%u"
#define XELION_UI_PIPE_NAME_FMT     "\\\\.\\pipe\\XelionUI_IPC_%lu"

#pragma pack(push, 1)

// Double-buffered BGRA32 framebuffer header placed at offset 0 of the Shared Memory mapping.
// Layout:
//   [0 .. 63]                     XelionFBHeader (64 bytes, aligned)
//   [slotOffset[0] .. +slotSize)  Slot 0 BGRA32 pixels (width * height * 4)
//   [slotOffset[1] .. +slotSize)  Slot 1 BGRA32 pixels (width * height * 4)
typedef struct XelionFBHeader {
    uint32_t magic;         // XELION_UI_FB_MAGIC
    uint32_t version;       // XELION_UI_IPC_VERSION
    uint32_t generation;    // Incremented on every resolution resize
    uint32_t width;         // Backbuffer width in pixels
    uint32_t height;        // Backbuffer height in pixels
    uint32_t stride;        // Row pitch in bytes (width * 4)
    volatile uint32_t activeSlot; // 0 or 1: reader reads activeSlot, writer writes activeSlot ^ 1
    volatile uint32_t frameSeq;   // Monotonic sequence incremented atomically after flip
    int32_t  dirtyX;        // Dirty rect X (clamped to [0, width])
    int32_t  dirtyY;        // Dirty rect Y (clamped to [0, height])
    int32_t  dirtyW;        // Dirty rect W
    int32_t  dirtyH;        // Dirty rect H
    uint32_t slotOffset[2]; // Byte offset from start of mapping for slot 0 and slot 1
    uint32_t reserved[2];   // Pad to 64 bytes
} XelionFBHeader;

typedef enum XelionIpcMsgType {
    XELION_IPC_NOP              = 0,

    // Client (x86) -> Host (x64)
    XELION_IPC_CMD_RESIZE       = 1,  // XelionIpcResize
    XELION_IPC_INPUT_MOUSE      = 2,  // XelionIpcMouse
    XELION_IPC_INPUT_WHEEL      = 3,  // XelionIpcWheel
    XELION_IPC_INPUT_KEY        = 4,  // XelionIpcKey
    XELION_IPC_INPUT_CHAR       = 5,  // XelionIpcChar
    XELION_IPC_GAME_TO_JS       = 6,  // XelionIpcEventHeader + eventName + jsonPayload
    XELION_IPC_CMD_SHUTDOWN     = 7,  // No payload

    // Host (x64) -> Client (x86)
    XELION_IPC_EVT_READY        = 100, // XelionIpcResize (initial generation ready)
    XELION_IPC_EVT_RESIZED      = 101, // XelionIpcResize (new generation mapping ready)
    XELION_IPC_EVT_FOCUS        = 102, // XelionIpcFocus (uiHasKeyboardFocus)
    XELION_IPC_JS_TO_GAME       = 103  // XelionIpcEventHeader + eventName + jsonPayload
} XelionIpcMsgType;

// Every message sent over the Named Pipe starts with this 8-byte header,
// immediately followed by payloadLen bytes.
typedef struct XelionIpcHeader {
    uint32_t type;          // XelionIpcMsgType
    uint32_t payloadLen;    // <= XELION_UI_MAX_PAYLOAD_BYTES
} XelionIpcHeader;

typedef struct XelionIpcResize {
    uint32_t width;
    uint32_t height;
    uint32_t generation;
} XelionIpcResize;

typedef enum XelionMouseEventType {
    XELION_MOUSE_MOVE       = 0,
    XELION_MOUSE_DOWN       = 1,
    XELION_MOUSE_UP         = 2
} XelionMouseEventType;

typedef enum XelionMouseButton {
    XELION_MOUSE_BTN_NONE   = 0,
    XELION_MOUSE_BTN_LEFT   = 1,
    XELION_MOUSE_BTN_MIDDLE = 2,
    XELION_MOUSE_BTN_RIGHT  = 3
} XelionMouseButton;

typedef struct XelionIpcMouse {
    uint8_t  eventType;     // XelionMouseEventType
    uint8_t  button;        // XelionMouseButton
    uint16_t modifiers;     // Bitmask: 1=Alt, 2=Ctrl, 4=Shift
    int32_t  x;
    int32_t  y;
} XelionIpcMouse;

typedef struct XelionIpcWheel {
    int32_t  deltaX;
    int32_t  deltaY;
    int32_t  x;
    int32_t  y;
} XelionIpcWheel;

typedef struct XelionIpcKey {
    uint8_t  isKeyUp;       // 0 = RawKeyDown, 1 = KeyUp
    uint8_t  isSystemKey;   // 1 for WM_SYSKEYDOWN / WM_SYSKEYUP
    uint16_t modifiers;     // Bitmask: 1=Alt, 2=Ctrl, 4=Shift
    uint32_t virtualKeyCode;
    uint32_t nativeKeyCode; // lParam from WM_KEYDOWN / WM_KEYUP
} XelionIpcKey;

typedef struct XelionIpcChar {
    uint16_t utf16Char;     // wParam from WM_CHAR
    uint16_t modifiers;     // Bitmask: 1=Alt, 2=Ctrl, 4=Shift
} XelionIpcChar;

typedef struct XelionIpcFocus {
    uint8_t  hasKeyboardFocus; // 1 = Vue input/textarea focused, 0 = game owns keyboard
    uint8_t  reserved[3];
} XelionIpcFocus;

// Followed immediately by nameLen bytes (UTF-8, no NUL) + dataLen bytes (UTF-8 JSON, no NUL).
typedef struct XelionIpcEventHeader {
    uint16_t nameLen;
    uint16_t reserved;
    uint32_t dataLen;
} XelionIpcEventHeader;

#pragma pack(pop)

// Compile-time layout sanity check across x86 and x64
typedef char xelion_assert_fb_header_size[(sizeof(XelionFBHeader) == 64) ? 1 : -1];
typedef char xelion_assert_ipc_header_size[(sizeof(XelionIpcHeader) == 8) ? 1 : -1];

#endif // XELION_PATCH_ULTRALIGHT_IPC_H
