export function connectMatchmaking(playerId, { onEvent, onOpen, onClose } = {}) {
  const proto = window.location.protocol === "https:" ? "wss" : "ws";
  const url = `${proto}://${window.location.host}/ws/matchmaking?player_id=${encodeURIComponent(playerId)}`;
  let ws;
  let closed = false;
  let retry = 800;

  const connect = () => {
    if (closed) return;
    ws = new WebSocket(url);
    ws.onopen = () => {
      retry = 800;
      onOpen?.();
    };
    ws.onmessage = (event) => {
      try {
        onEvent?.(JSON.parse(event.data));
      } catch {
        /* ignore malformed frames */
      }
    };
    ws.onclose = () => {
      onClose?.();
      if (!closed) {
        window.setTimeout(connect, retry);
        retry = Math.min(retry * 1.6, 8000);
      }
    };
    ws.onerror = () => {
      ws.close();
    };
  };

  connect();

  return () => {
    closed = true;
    if (ws && (ws.readyState === WebSocket.OPEN || ws.readyState === WebSocket.CONNECTING)) {
      ws.close();
    }
  };
}
