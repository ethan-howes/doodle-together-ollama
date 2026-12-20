(() => {
  "use strict";

  const $ = (id) => document.getElementById(id);
  const SESSION_KEY = "doodle_session_v1";

  const joinScreen = $("join-screen");
  const gameScreen = $("game-screen");
  const joinForm = $("join-form");
  const roomInput = $("room-input");
  const nameInput = $("name-input");
  const joinError = $("join-error");

  const roomCodeEl = $("room-code");
  const roundInfoEl = $("round-info");
  const timerEl = $("timer");
  const connectionEl = $("connection-status");

  const canvas = $("canvas");
  const ctx = canvas.getContext("2d");
  const roundOverlay = $("round-overlay");
  const overlayTitle = $("overlay-title");
  const overlayWord = $("overlay-word");
  const overlayDetail = $("overlay-detail");

  const artistTools = $("artist-tools");
  const colorInput = $("color-input");
  const swatches = $("swatches");
  const brushInput = $("brush-input");
  const toolHint = $("tool-hint");

  const roleBadge = $("role-badge");
  const roleText = $("role-text");
  const wordDisplay = $("word-display");
  const startBtn = $("start-btn");

  const playersList = $("players-list");
  const historyList = $("history-list");
  const chatLog = $("chat-log");
  const guessForm = $("guess-form");
  const guessInput = $("guess-input");
  const guessBtn = $("guess-btn");
  const toastEl = $("toast");

  let ws = null;
  let joined = false;
  let wantConnection = false;
  let reconnectTimer = null;

  let currentRoom = "";
  let currentName = "";
  let currentToken = "";
  let myId = "";
  let state = null;
  let strokes = new Map();
  let lastRev = 0;
  let deadline = null;
  let canDraw = false;

  let drawPending = false;
  let toastTimer = null;

  // Drawing state
  const sessionPrefix = Math.random().toString(36).slice(2, 8);
  let seq = 0;
  let pointerDown = false;
  let activePointer = null;
  let currentStroke = null;
  let pendingPoints = [];
  let flushTimer = null;

  function storeSession() {
    try {
      localStorage.setItem(
        SESSION_KEY,
        JSON.stringify({ room: currentRoom, name: currentName, token: currentToken })
      );
    } catch (_) {
      /* storage unavailable; reconnect still works for this page load */
    }
  }

  function loadSession() {
    try {
      const raw = localStorage.getItem(SESSION_KEY);
      if (!raw) return null;
      const s = JSON.parse(raw);
      if (s && typeof s.room === "string" && typeof s.name === "string") return s;
    } catch (_) {}
    return null;
  }

  function clearSession() {
    try {
      localStorage.removeItem(SESSION_KEY);
    } catch (_) {}
  }

  function toast(text) {
    toastEl.textContent = text;
    toastEl.classList.remove("hidden");
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => toastEl.classList.add("hidden"), 3200);
  }

  function setConnection(text, cls) {
    connectionEl.textContent = text;
    connectionEl.className = "connection" + (cls ? " " + cls : "");
  }

  function wsSend(obj) {
    if (ws && ws.readyState === WebSocket.OPEN) {
      ws.send(JSON.stringify(obj));
      return true;
    }
    return false;
  }

  function scheduleReconnect() {
    if (reconnectTimer || !wantConnection) return;
    reconnectTimer = setTimeout(() => {
      reconnectTimer = null;
      connect();
    }, 1200);
  }

  function connect() {
    if (ws && (ws.readyState === WebSocket.OPEN || ws.readyState === WebSocket.CONNECTING)) return;
    const proto = location.protocol === "https:" ? "wss:" : "ws:";
    setConnection("Connecting…", "");
    const socket = new WebSocket(`${proto}//${location.host}/ws`);
    ws = socket;

    socket.onopen = () => {
      if (ws !== socket) return;
      wsSend({
        type: "join",
        room: currentRoom,
        name: currentName,
        token: currentToken || "",
      });
    };

    socket.onmessage = (event) => {
      if (ws !== socket) return;
      let msg;
      try {
        msg = JSON.parse(event.data);
      } catch (_) {
        return;
      }
      handleMessage(msg);
    };

    socket.onclose = () => {
      if (ws !== socket) return;
      ws = null;
      setConnection("Disconnected — reconnecting…", "down");
      scheduleReconnect();
    };

    socket.onerror = () => {
      /* onclose handles reconnect */
    };
  }

  function joinRoom(room, name, token) {
    currentRoom = room;
    currentName = name;
    currentToken = token || "";
    wantConnection = true;
    joinError.textContent = "";
    connect();
  }

  joinForm.addEventListener("submit", (e) => {
    e.preventDefault();
    const room = roomInput.value.trim().toUpperCase();
    const name = nameInput.value.trim();
    if (!room || !name) return;
    roomInput.value = room;
    const saved = loadSession();
    const token = saved && saved.room === room ? saved.token : "";
    joined = false;
    joinRoom(room, name, token);
  });

  function showJoinError(message) {
    joinError.textContent = message;
  }

  function handleMessage(msg) {
    switch (msg.type) {
      case "joined":
        myId = msg.playerId;
        currentToken = msg.token;
        currentRoom = msg.roomCode;
        roomCodeEl.textContent = msg.roomCode;
        joined = true;
        wantConnection = true;
        storeSession();
        joinScreen.classList.add("hidden");
        gameScreen.classList.remove("hidden");
        setConnection("Connected", "ok");
        resizeCanvasSoon();
        break;
      case "state":
        applyState(msg.state);
        break;
      case "stroke":
        applyStroke(msg);
        break;
      case "chat":
        appendChat(msg);
        break;
      case "error":
        if (!joined) {
          showJoinError(msg.message || "Could not join room");
          wantConnection = false;
          clearSession();
          if (ws) {
            const s = ws;
            ws = null;
            s.close();
          }
        } else {
          toast(msg.message || "Something went wrong");
        }
        break;
      default:
        break;
    }
  }

  function applyState(next) {
    state = next;
    if (next.you) myId = next.you;

    strokes = new Map();
    for (const s of next.strokes || []) {
      strokes.set(s.id, {
        id: s.id,
        artistId: s.artistId,
        color: s.color,
        width: s.width,
        points: (s.points || []).map((p) => ({ x: p.x, y: p.y })),
        done: !!s.done,
      });
    }
    lastRev = next.rev || 0;

    roomCodeEl.textContent = next.roomCode;
    renderState();
    requestDraw();
  }

  function me() {
    if (!state) return null;
    return state.players.find((p) => p.id === state.you) || null;
  }

  function renderState() {
    if (!state) return;
    const my = me();
    const role = my ? my.role : "";
    const phase = state.phase;

    let roundText = "Lobby";
    if (phase === "playing") roundText = `Round ${state.round.number}`;
    else if (phase === "round_end") roundText = `Round ${state.round.number} ended`;
    roundInfoEl.textContent = roundText;

    // Deadline for smooth local countdown
    if (phase === "playing") {
      deadline = performance.now() + (state.round.timeLeftMs || 0);
    } else {
      deadline = null;
    }

    // Players
    playersList.textContent = "";
    for (const p of state.players) {
      const li = document.createElement("li");
      li.className = "player-row" + (p.connected ? "" : " offline");

      const dot = document.createElement("span");
      dot.className = "dot";
      li.appendChild(dot);

      const name = document.createElement("span");
      name.className = "player-name";
      name.textContent = p.name;
      if (p.id === state.you) {
        const tag = document.createElement("span");
        tag.className = "you-tag";
        tag.textContent = "YOU";
        name.appendChild(tag);
      }
      li.appendChild(name);

      const roleEl = document.createElement("span");
      roleEl.className = "player-role";
      if (phase === "lobby" || !p.role) roleEl.textContent = "—";
      else roleEl.textContent = p.role === "artist" ? "✏️ artist" : "🤔 guesser";
      li.appendChild(roleEl);

      const score = document.createElement("span");
      score.className = "player-score";
      score.textContent = String(p.score);
      li.appendChild(score);

      playersList.appendChild(li);
    }

    // Role card
    roleBadge.className = "role-badge";
    wordDisplay.className = "word-display";
    if (phase === "lobby") {
      roleBadge.classList.add("lobby");
      roleBadge.textContent = "Lobby";
      const connected = state.players.filter((p) => p.connected).length;
      roleText.textContent =
        connected >= 3
          ? "Everyone is here — ready to start!"
          : `Waiting for players (${connected}/3 minimum)…`;
      wordDisplay.classList.add("hidden");
      startBtn.classList.toggle("hidden", !state.canStart);
    } else if (phase === "playing") {
      if (role === "artist") {
        roleBadge.classList.add("artist");
        roleBadge.textContent = "Artist";
        roleText.textContent = "Draw the word — don't say it!";
        wordDisplay.classList.remove("hidden");
        wordDisplay.textContent = state.round.word || "";
      } else {
        roleBadge.classList.add("guesser");
        roleBadge.textContent = "Guesser";
        roleText.textContent = "Guess what the artists are drawing!";
        wordDisplay.classList.remove("hidden");
        wordDisplay.classList.add("guesser-msg");
        wordDisplay.textContent = "The word is hidden from guessers";
      }
      startBtn.classList.add("hidden");
    } else {
      roleBadge.classList.add("lobby");
      roleBadge.textContent = "Round over";
      roleText.textContent = "Next round starting soon…";
      wordDisplay.classList.add("hidden");
      startBtn.classList.add("hidden");
    }

    // Tools / drawing permission
    canDraw = phase === "playing" && role === "artist";
    artistTools.classList.toggle("hidden", !canDraw);
    canvas.classList.toggle("disabled", !canDraw);
    if (phase === "lobby") {
      toolHint.textContent = "Drawing starts when the round begins.";
    } else if (phase === "playing") {
      toolHint.textContent = canDraw ? "Draw with mouse or touch" : "Only artists can draw";
    } else {
      toolHint.textContent = "Waiting for the next round";
    }
    if (!canDraw && pointerDown) {
      cancelDrawing();
    }

    // Guess box
    const canGuess = phase === "playing" && role === "guesser";
    guessInput.disabled = !canGuess;
    guessBtn.disabled = !canGuess;
    if (canGuess) {
      guessInput.placeholder = "Type your guess…";
    } else if (phase === "playing") {
      guessInput.placeholder = "Only guessers can submit guesses";
    } else {
      guessInput.placeholder = "Guessing opens during a round";
    }

    // Round end overlay
    if (phase === "round_end") {
      roundOverlay.classList.remove("hidden", "win", "loss");
      if (state.round.result === "win") {
        roundOverlay.classList.add("win");
        overlayTitle.textContent = "Correct guess!";
        overlayWord.textContent = state.round.winnerName
          ? `${state.round.winnerName} guessed “${state.round.word}”`
          : `The word was “${state.round.word}”`;
        overlayDetail.textContent = "Everyone wins points. Next round starting soon…";
      } else {
        roundOverlay.classList.add("loss");
        overlayTitle.textContent = "Time's up!";
        overlayWord.textContent = `The word was “${state.round.word}”`;
        overlayDetail.textContent = "No correct guess this round. Next round starting soon…";
      }
    } else {
      roundOverlay.classList.add("hidden");
    }

    renderHistory(state);
  }

  function renderHistory(st) {
    historyList.textContent = "";
    const entries = st.history || [];
    if (!entries.length) {
      const empty = document.createElement("div");
      empty.className = "history-empty";
      empty.textContent = "No rounds played yet.";
      historyList.appendChild(empty);
      return;
    }
    for (const h of entries) {
      const isWin = h.result === "win";
      const entry = document.createElement("div");
      entry.className = "history-entry " + (isWin ? "win" : "loss");

      const top = document.createElement("div");
      top.className = "history-top";
      const round = document.createElement("span");
      round.className = "history-round";
      round.textContent = "Round " + h.round;
      top.appendChild(round);
      const result = document.createElement("span");
      result.className = "history-result " + (isWin ? "win" : "loss");
      result.textContent = isWin ? "Win" : "Loss";
      top.appendChild(result);
      entry.appendChild(top);

      const word = document.createElement("div");
      word.className = "history-word";
      word.textContent = h.word || "";
      entry.appendChild(word);

      if (isWin && h.winnerName) {
        const winner = document.createElement("div");
        winner.className = "history-detail";
        winner.textContent = h.winnerName + " guessed it";
        entry.appendChild(winner);
      }
      if (h.artists && h.artists.length) {
        const artists = document.createElement("div");
        artists.className = "history-detail history-artists";
        artists.textContent = "Artists: " + h.artists.join(", ");
        entry.appendChild(artists);
      }
      historyList.appendChild(entry);
    }
  }

  function appendChat(msg) {
    const div = document.createElement("div");
    if (msg.kind === "system") {
      div.className = "chat-msg system";
      div.textContent = msg.text;
    } else {
      div.className = "chat-msg" + (msg.correct ? " correct" : "");
      const who = document.createElement("span");
      who.className = "who";
      who.textContent = (msg.name || "Player") + ":";
      div.appendChild(who);
      div.appendChild(document.createTextNode(msg.text || ""));
      if (msg.correct) {
        div.appendChild(document.createTextNode(" ✓"));
      }
    }
    chatLog.appendChild(div);
    while (chatLog.children.length > 250) {
      chatLog.removeChild(chatLog.firstChild);
    }
    chatLog.scrollTop = chatLog.scrollHeight;
  }

  function applyStroke(ev) {
    if (!state) return;
    if (ev.round !== state.round.number) return;
    if (ev.rev <= lastRev) return;
    lastRev = ev.rev;

    let s = strokes.get(ev.id);
    if (!s) {
      s = {
        id: ev.id,
        artistId: ev.artistId,
        color: ev.color,
        width: ev.width,
        points: [],
        done: false,
      };
      strokes.set(ev.id, s);
    }
    if (ev.color) s.color = ev.color;
    if (ev.width) s.width = ev.width;

    const incoming = ev.points || [];
    if (ev.offset <= s.points.length) {
      const skip = Math.max(0, s.points.length - ev.offset);
      if (skip < incoming.length) {
        for (let i = skip; i < incoming.length; i++) {
          s.points.push({ x: incoming[i].x, y: incoming[i].y });
        }
      }
    } else {
      for (const p of incoming) s.points.push({ x: p.x, y: p.y });
    }
    if (ev.done) s.done = true;
    requestDraw();
  }

  function requestDraw() {
    if (drawPending) return;
    drawPending = true;
    requestAnimationFrame(() => {
      drawPending = false;
      draw();
    });
  }

  function drawStroke(s, w, h) {
    const pts = s.points;
    if (!pts.length) return;
    const lw = Math.max(1, s.width * w);
    ctx.strokeStyle = s.color;
    ctx.fillStyle = s.color;
    ctx.lineWidth = lw;
    ctx.lineCap = "round";
    ctx.lineJoin = "round";
    if (pts.length === 1) {
      ctx.beginPath();
      ctx.arc(pts[0].x * w, pts[0].y * h, lw / 2, 0, Math.PI * 2);
      ctx.fill();
      return;
    }
    ctx.beginPath();
    ctx.moveTo(pts[0].x * w, pts[0].y * h);
    for (let i = 1; i < pts.length - 1; i++) {
      const p = pts[i];
      const next = pts[i + 1];
      const midX = ((p.x + next.x) / 2) * w;
      const midY = ((p.y + next.y) / 2) * h;
      ctx.quadraticCurveTo(p.x * w, p.y * h, midX, midY);
    }
    const last = pts[pts.length - 1];
    ctx.lineTo(last.x * w, last.y * h);
    ctx.stroke();
  }

  function draw() {
    const w = canvas.clientWidth || 800;
    const h = canvas.clientHeight || 600;
    const dpr = window.devicePixelRatio || 1;
    const pw = Math.round(w * dpr);
    const ph = Math.round(h * dpr);
    if (canvas.width !== pw || canvas.height !== ph) {
      canvas.width = pw;
      canvas.height = ph;
    }
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.fillStyle = "#ffffff";
    ctx.fillRect(0, 0, w, h);
    for (const s of strokes.values()) {
      drawStroke(s, w, h);
    }
  }

  function resizeCanvasSoon() {
    requestAnimationFrame(() => {
      draw();
    });
  }

  window.addEventListener("resize", resizeCanvasSoon);
  if (window.ResizeObserver) {
    new ResizeObserver(resizeCanvasSoon).observe(canvas.parentElement);
  }

  // ---------- Drawing input ----------

  function clamp01(v) {
    if (v < 0) return 0;
    if (v > 1) return 1;
    return v;
  }

  function eventPoint(e) {
    const rect = canvas.getBoundingClientRect();
    if (rect.width === 0 || rect.height === 0) return { x: 0, y: 0 };
    return {
      x: clamp01((e.clientX - rect.left) / rect.width),
      y: clamp01((e.clientY - rect.top) / rect.height),
    };
  }

  function brushWidthNorm() {
    const px = parseFloat(brushInput.value) || 8;
    const w = canvas.clientWidth || 800;
    return Math.min(0.08, Math.max(0.0025, px / w));
  }

  function sendStroke(points, done) {
    if (!currentStroke) return;
    wsSend({
      type: "stroke",
      strokeId: currentStroke.strokeId,
      color: currentStroke.color,
      width: currentStroke.width,
      points,
      done,
    });
  }

  function flushPending(done) {
    if (flushTimer) {
      clearTimeout(flushTimer);
      flushTimer = null;
    }
    if (!currentStroke) return;
    const points = pendingPoints;
    pendingPoints = [];
    if (!points.length && !done) return;
    sendStroke(points, done);
  }

  function cancelDrawing() {
    pointerDown = false;
    activePointer = null;
    currentStroke = null;
    pendingPoints = [];
    if (flushTimer) {
      clearTimeout(flushTimer);
      flushTimer = null;
    }
  }

  canvas.addEventListener("pointerdown", (e) => {
    if (!canDraw) return;
    e.preventDefault();
    try {
      canvas.setPointerCapture(e.pointerId);
    } catch (_) {}
    pointerDown = true;
    activePointer = e.pointerId;
    seq += 1;
    currentStroke = {
      strokeId: `${sessionPrefix}-${seq}`,
      color: colorInput.value,
      width: brushWidthNorm(),
    };
    pendingPoints = [];
    sendStroke([eventPoint(e)], false);
  });

  canvas.addEventListener("pointermove", (e) => {
    if (!pointerDown || e.pointerId !== activePointer || !currentStroke) return;
    e.preventDefault();
    pendingPoints.push(eventPoint(e));
    if (!flushTimer) {
      flushTimer = setTimeout(() => {
        flushTimer = null;
        flushPending(false);
      }, 20);
    }
  });

  function endStroke(e) {
    if (!pointerDown || (e && e.pointerId !== activePointer) || !currentStroke) return;
    if (e) pendingPoints.push(eventPoint(e));
    const stroke = currentStroke;
    const points = pendingPoints;
    if (flushTimer) {
      clearTimeout(flushTimer);
      flushTimer = null;
    }
    pendingPoints = [];
    pointerDown = false;
    activePointer = null;
    currentStroke = null;
    if (points.length) {
      wsSend({
        type: "stroke",
        strokeId: stroke.strokeId,
        color: stroke.color,
        width: stroke.width,
        points,
        done: true,
      });
    }
  }

  canvas.addEventListener("pointerup", endStroke);
  canvas.addEventListener("pointercancel", endStroke);

  // Toolbar
  for (const btn of swatches.querySelectorAll(".swatch")) {
    btn.addEventListener("click", () => {
      colorInput.value = btn.dataset.color;
    });
  }

  startBtn.addEventListener("click", () => {
    wsSend({ type: "start" });
  });

  guessForm.addEventListener("submit", (e) => {
    e.preventDefault();
    const text = guessInput.value.trim();
    if (!text) return;
    if (!wsSend({ type: "guess", text })) {
      toast("Not connected");
      return;
    }
    guessInput.value = "";
  });

  // Timer tick
  setInterval(() => {
    if (deadline == null) {
      timerEl.textContent = "--";
      timerEl.classList.remove("low");
      return;
    }
    const left = Math.max(0, deadline - performance.now());
    const secs = Math.ceil(left / 1000);
    const mm = Math.floor(secs / 60);
    const ss = secs % 60;
    timerEl.textContent = `${mm}:${String(ss).padStart(2, "0")}`;
    timerEl.classList.toggle("low", left <= 15000);
  }, 100);

  // Auto-reconnect from a previous session (covers page refresh mid-round).
  const saved = loadSession();
  if (saved) {
    roomInput.value = saved.room;
    nameInput.value = saved.name;
    joined = false;
    joinRoom(saved.room, saved.name, saved.token || "");
  }
})();
