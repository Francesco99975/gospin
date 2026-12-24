# WebSocket suite

Real-time events between the Go server and an htmx web app or a Flutter app.

## 1. How it fits together

Use HTTP for reading and writing data. Use the socket to say **"something changed"**; the client then fetches the new data over HTTP. This keeps authorization and validation in your HTTP handlers, and a missed message is repaired by one refetch.

```
client ── GET /ws (upgrade) ──────────▶ server
client ◀── {"type":"newcategory",...} ─ server
client ── GET /categories ────────────▶ server
```

## 2. Server setup

`router.go`:

```go
wsManager := connections.NewManager(ctx) // cancel ctx on SIGTERM to close sockets
e.GET("/ws", wsManager.ServeWS)
```

The configured app URL (`boot.Environment.URL`) must have the same scheme, host and port as the `Origin` clients send.

### Announce changes from the server (preferred)

After a successful write in an HTTP handler:

```go
payload, err := json.Marshal(map[string]string{"id": category.ID, "name": category.Name})
if err != nil {
	return err
}
wsManager.BroadcastEvent(connections.Event{Type: connections.EventNewCategory, Payload: payload})
```

`BroadcastEvent` reaches **every** client, admins included, so send nothing private.

### Admin login route

```go
e.POST("/admin/ws-otp", func(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.JSON(http.StatusOK, map[string]string{"otp": wsManager.GenerateNewOtp()})
}, requireAdmin) // your own auth middleware. Never expose this route without it.
```

## 3. Protocol

Every message is one JSON text frame: `{"type": "...", "payload": {...}}`.

| Type | Direction | Payload | Notes |
|---|---|---|---|
| `otp` | client → server | `{"otp":"..."}` | Moves the client to the admin room |
| `newcategory` | admin → server → non-admins | any JSON | Forwarded unchanged |
| `error` | server → client | `{"message":"invalid request"}` | Your last message was rejected |

A successful `otp` gets **no reply**. Messages are handled in order, so you can send `newcategory` straight after it, and a failure shows up as `error`.

### Limits

| Limit | Value |
|---|---|
| Incoming message size | 4096 bytes |
| Message rate | 10/s, bursts of 20 |
| Rejected messages before disconnect | 5 |
| Connections | 10 per IP, 1000 in total |
| Outgoing queue per client | 64 |
| Ping / pong timeout | 54 s / 60 s |
| OTP | single use, 5 s |

### How connections end

| What the client sees | Meaning |
|---|---|
| HTTP 403 | Wrong or missing `Origin` |
| HTTP 400 | Not a WebSocket request |
| Close 1013 | Connection limit reached, or server shutting down |
| Close 1009 | Message too large |
| Close 1005 | Removed by the server: rate limit, bad messages, slow reader or shutdown |
| Close 1006 | Network or process died |

In every case: **reconnect with backoff, then refetch.** There is no replay of missed events. An admin must also request a new OTP.

## 4. htmx web app

This works with htmx 2 and htmx 4 and needs no WebSocket extension. The `hx-ws` / `ws` extensions expect HTML from the server and send form fields, which is not this protocol.

### `frontend/src/lib/socket.ts`

It lives in `lib/` so your Vite input globs don't build it as a separate entry.

```ts
type WsEvent = { type: string; payload?: unknown };

let socket: WebSocket | undefined;
let attempt = 0;

const emit = (name: string, detail?: unknown) =>
  document.body.dispatchEvent(new CustomEvent(name, { detail }));

export function send(type: string, payload: unknown): boolean {
  if (socket?.readyState !== WebSocket.OPEN) return false;
  socket.send(JSON.stringify({ type, payload }));
  return true;
}

async function loginAsAdmin(): Promise<void> {
  const csrf = document.querySelector<HTMLMetaElement>('meta[name="csrf-token"]')?.content ?? "";
  const res = await fetch("/admin/ws-otp", { method: "POST", headers: { "X-CSRF-Token": csrf } });
  if (!res.ok) return;
  const { otp } = (await res.json()) as { otp: string };
  send("otp", { otp });
}

function connect(): void {
  const scheme = location.protocol === "https:" ? "wss" : "ws";
  socket = new WebSocket(`${scheme}://${location.host}/ws`);
  let stable: number | undefined;

  socket.onopen = () => {
    // Reset the backoff only once the connection has survived a while.
    stable = window.setTimeout(() => (attempt = 0), 10_000);
    if (document.body.dataset.wsAdmin !== undefined) void loginAsAdmin();
    emit("ws:connected");
  };

  socket.onmessage = ({ data }) => {
    try {
      const event = JSON.parse(data as string) as WsEvent;
      emit(`ws:${event.type}`, event.payload);
    } catch {
      console.warn("unreadable websocket message");
    }
  };

  socket.onclose = () => {
    window.clearTimeout(stable);
    const limit = Math.min(30_000, 1000 * 2 ** attempt++);
    window.setTimeout(connect, Math.random() * limit); // jitter spreads reconnects
  };
}

connect();
```

Add to `src/index.ts`:

```ts
import "./lib/socket";
```

### Markup

```html
<ul id="categories"
    hx-get="/categories"
    hx-trigger="load, ws:newcategory from:body, ws:connected from:body"
    hx-swap="innerHTML">
</ul>
```

`/categories` returns the `<li>` elements rendered by templ. `ws:connected` catches up after a reconnect.

- Admin pages: put `data-ws-admin` on `<body>`. Admins don't receive client-sent `newcategory`, so update their view from the HTTP response.
- Match the CSRF meta tag and header name to your CSRF middleware.
- If your CSP sets `connect-src` or `default-src`, it must allow `'self'`.
- Never put payload text into `innerHTML`. A refetched templ fragment is escaped for you.

## 5. Flutter app

```yaml
dependencies:
  web_socket_channel: ^3.0.3
  http: ^1.2.0
```

Native apps send no `Origin` by default and would get a 403, so set it. Browsers set it themselves and don't allow custom headers. Use one file per platform.

`lib/socket/connect_io.dart`:

```dart
import 'package:web_socket_channel/io.dart';
import 'package:web_socket_channel/web_socket_channel.dart';

WebSocketChannel open(Uri url, String origin) => IOWebSocketChannel.connect(
      url,
      headers: {'Origin': origin},
      pingInterval: const Duration(seconds: 20),
      connectTimeout: const Duration(seconds: 10),
    );
```

`lib/socket/connect_web.dart` (Flutter web must be served from the app URL):

```dart
import 'package:web_socket_channel/web_socket_channel.dart';

WebSocketChannel open(Uri url, String origin) => WebSocketChannel.connect(url);
```

`lib/socket/app_socket.dart`:

```dart
import 'dart:async';
import 'dart:convert';
import 'dart:math';

import 'package:web_socket_channel/web_socket_channel.dart';

import 'connect_web.dart' if (dart.library.io) 'connect_io.dart';

class WsEvent {
  WsEvent(this.type, [this.payload]);
  final String type;
  final Object? payload;
}

class AppSocket {
  AppSocket({required this.origin, this.fetchOtp});

  /// For example https://yourdomain.com
  final String origin;

  /// Admins only: calls POST /admin/ws-otp with your auth.
  final Future<String> Function()? fetchOtp;

  final _events = StreamController<WsEvent>.broadcast();
  Stream<WsEvent> get events => _events.stream;

  WebSocketChannel? _channel;
  Timer? _retry;
  int _attempt = 0;
  bool _disposed = false;

  Uri get _url {
    final base = Uri.parse(origin);
    return base.replace(scheme: base.scheme == 'https' ? 'wss' : 'ws', path: '/ws');
  }

  Future<void> connect() async {
    if (_disposed) return;
    _retry?.cancel();
    final channel = open(_url, origin);
    _channel = channel;
    try {
      await channel.ready;
    } catch (_) {
      _reconnect(channel);
      return;
    }

    final openedAt = DateTime.now();
    channel.stream.listen(
      _onMessage,
      onError: (_) {},
      onDone: () {
        if (DateTime.now().difference(openedAt).inSeconds >= 10) _attempt = 0;
        _reconnect(channel);
      },
    );

    if (fetchOtp != null) {
      try {
        send('otp', {'otp': await fetchOtp!()});
      } catch (_) {
        _events.add(WsEvent('admin_login_failed'));
      }
    }
    if (!_disposed) _events.add(WsEvent('connected'));
  }

  void send(String type, Object payload) =>
      _channel?.sink.add(jsonEncode({'type': type, 'payload': payload}));

  void _onMessage(dynamic data) {
    try {
      final json = jsonDecode(data as String) as Map<String, dynamic>;
      _events.add(WsEvent(json['type'] as String, json['payload']));
    } catch (_) {
      // Ignore anything that is not a valid event.
    }
  }

  void _reconnect(WebSocketChannel closed) {
    if (_disposed || closed != _channel) return;
    _channel = null;
    final limit = min(30000, 1000 * (1 << min(_attempt++, 5)));
    _retry = Timer(Duration(milliseconds: Random().nextInt(limit)), connect);
  }

  Future<void> dispose() async {
    _disposed = true;
    _retry?.cancel();
    await _channel?.sink.close();
    await _events.close();
  }
}
```

### Use it

Create **one** instance for the whole app, not one per screen.

```dart
class _CategoriesState extends State<Categories> {
  late final StreamSubscription<WsEvent> _sub;

  @override
  void initState() {
    super.initState();
    _reload();
    _sub = widget.socket.events
        .where((e) => e.type == 'newcategory' || e.type == 'connected')
        .listen((_) => _reload());
  }

  @override
  void dispose() {
    _sub.cancel();
    super.dispose();
  }
  // _reload() fetches the categories over HTTP and calls setState.
}
```

Mobile systems may suspend sockets in the background. The retry logic recovers on return. Use push notifications for anything that must arrive while the app is closed.

The `Origin` check protects browser users only: any non-browser program can fake the header. It is not authentication.

## 6. Adding an event

1. Add a constant in `event.go`.
2. For client-to-server events, write a handler, check the sender's room, validate the payload, and register it in `setupEventHandlers`.
3. Handle `ws:<type>` in htmx triggers, or `e.type` in Flutter.
