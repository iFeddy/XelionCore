// XelionCore — Live Game Asset Provider (SHN + DDS -> JSON / PNG) for Ultralight Host
// Reads directly from ..\ressystem\*.shn and ..\resmenu\Icon\*.dds without duplicating assets.

#ifndef XELION_GAME_ASSETS_H
#define XELION_GAME_ASSETS_H

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

// Initializes internal locks and stores gameRootDir (parent of rescoreDir).
void GameAssets_Init(const char* rescoreDir);

// When true (e.g. HTTP dev server via xelion_ui.ini), item iconUrl is emitted as
// an in-memory data:image/png;base64,... URI so WebKit does not block file:/// icons.
// When false (default file:///ui/index.html), uses file:///game-asset/icon/<file>/<idx>.png.
void GameAssets_SetUseDataUrls(bool useDataUrls);

// Returns true if virtual path starts with "game-asset/".
bool GameAssets_IsVirtualPath(const char* relPath, size_t relLen);

// Returns true if the requested virtual game-asset path can be served.
bool GameAssets_Exists(const char* relPath, size_t relLen);

// Returns MIME type ("image/png" or "application/json") for a virtual game-asset path.
const char* GameAssets_GetMimeType(const char* relPath, size_t relLen);

// Allocates (via malloc) and returns the response payload for a virtual game-asset path.
// Caller owns the returned buffer (must free()). Returns NULL on failure.
uint8_t* GameAssets_Open(const char* relPath, size_t relLen, size_t* outSize);

#endif // XELION_GAME_ASSETS_H
