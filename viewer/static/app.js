/* ─── State ──────────────────────────────────────────────────────────────── */
const state = {
  branch: null,
  commits: [],
  selectedCommit: null,
  session: null,
  selectedSessionIndex: 0,
  activeView: 'transcript', // 'transcript' | 'diff'
};

/* ─── DOM refs ───────────────────────────────────────────────────────────── */
const $ = (id) => document.getElementById(id);
const branchSelect   = $('branch-select');
const commitListEl   = $('commit-list');
const sessionDetailEl= $('session-detail');
const transcriptEl   = $('transcript');
const diffViewEl     = $('diff-view');
const sessionTabsEl  = $('session-tabs');
const repoPathEl     = $('repo-path');
const tabTranscript  = $('tab-transcript');
const tabDiff        = $('tab-diff');
const filterDropdownEl = $('filter-dropdown');
const filterBtnEl      = $('filter-btn');
const filterMenuEl     = $('filter-menu');

/* ─── API helpers ────────────────────────────────────────────────────────── */
async function apiFetch(url) {
  const res = await fetch(url);
  if (!res.ok) {
    const body = await res.json().catch(() => ({ error: res.statusText }));
    throw new Error(body.error || res.statusText);
  }
  return res.json();
}

/* ─── Init ───────────────────────────────────────────────────────────────── */
async function init() {
  // View tab switchers
  tabTranscript.addEventListener('click', () => switchView('transcript'));
  tabDiff.addEventListener('click', () => switchView('diff'));

  // Transcript category filter dropdown
  filterBtnEl.addEventListener('click', (e) => {
    e.stopPropagation();
    filterMenuEl.classList.toggle('open');
  });
  document.addEventListener('click', (e) => {
    if (!filterDropdownEl.contains(e.target)) filterMenuEl.classList.remove('open');
  });
  filterMenuEl.addEventListener('change', applyTranscriptFilter);

  try {
    const status = await apiFetch('/api/status');
    repoPathEl.textContent = status.repo_path;

    if (!status.has_checkpoints) {
      showBanner('entire/checkpoints/v1 branch not found. Run `entire enable` in this repository.');
    }

    const branches = await apiFetch('/api/branches');
    if (branches && branches.length > 0) {
      branches.forEach(b => {
        const opt = document.createElement('option');
        opt.value = opt.textContent = b;
        if (b === status.current_branch) opt.selected = true;
        branchSelect.appendChild(opt);
      });
      state.branch = branchSelect.value;
    } else {
      // No commits yet — show placeholder
      const opt = document.createElement('option');
      opt.value = 'main'; opt.textContent = 'main (no commits)';
      branchSelect.appendChild(opt);
      state.branch = 'main';
    }

    branchSelect.addEventListener('change', () => {
      state.branch = branchSelect.value;
      loadCommits();
    });

    await loadCommits();
  } catch (err) {
    showError('Init failed: ' + err.message);
  }
}

/* ─── View switching ─────────────────────────────────────────────────────── */
function switchView(view) {
  state.activeView = view;
  tabTranscript.classList.toggle('active', view === 'transcript');
  tabDiff.classList.toggle('active', view === 'diff');
  transcriptEl.style.display = view === 'transcript' ? '' : 'none';
  diffViewEl.style.display   = view === 'diff'        ? '' : 'none';
  sessionTabsEl.style.display = view === 'transcript' ? '' : 'none';
  if (view === 'diff' && state.selectedCommit) {
    loadDiff(state.selectedCommit.hash);
  }
}

function showBanner(msg) {
  const el = document.createElement('div');
  el.style.cssText = 'background:#f0883e22;border:1px solid #f0883e44;border-radius:6px;padding:10px 14px;font-size:12px;color:#f0883e;margin-bottom:12px;';
  el.textContent = msg;
  commitListEl.prepend(el);
}

function showError(msg) {
  commitListEl.innerHTML = `<div class="loading" style="color:var(--red)">${escHtml(msg)}</div>`;
}

/* ─── Commits ────────────────────────────────────────────────────────────── */
async function loadCommits() {
  commitListEl.innerHTML = '<div class="loading">Loading commits...</div>';
  sessionDetailEl.innerHTML = '<div class="empty-state">Select a commit with an AI session</div>';
  transcriptEl.innerHTML = '<div class="empty-state">Select a session to view the transcript</div>';
  sessionTabsEl.innerHTML = '';
  state.selectedCommit = null;

  try {
    const commits = await apiFetch(`/api/commits?branch=${encodeURIComponent(state.branch)}`);
    state.commits = commits || [];
    renderCommits();
  } catch (err) {
    showError('Failed to load commits: ' + err.message);
  }
}

function renderCommits() {
  if (!state.commits || state.commits.length === 0) {
    commitListEl.innerHTML = '<div class="empty-state">No commits on this branch</div>';
    return;
  }
  commitListEl.innerHTML = '';
  state.commits.forEach(c => {
    const item = document.createElement('div');
    item.className = 'commit-item' + (c.checkpoint_id ? '' : '');
    item.dataset.hash = c.hash;

    const hasSession = !!c.checkpoint_id;
    const date = new Date(c.timestamp).toLocaleDateString('ja-JP', { month: 'short', day: 'numeric' });

    item.innerHTML = `
      <div class="commit-top">
        <span class="commit-dot ${hasSession ? 'has-session' : ''}"></span>
        <span class="commit-hash">${escHtml(c.short_hash)}</span>
        ${hasSession ? '<span class="badge-ai">AI</span>' : ''}
      </div>
      <div class="commit-subject">${escHtml(c.subject)}</div>
      <div class="commit-meta">
        <span>${escHtml(date)}</span>
        ${c.attribution ? `<span class="attribution">${escHtml(c.attribution)}</span>` : ''}
      </div>
    `;

    item.addEventListener('click', () => selectCommit(c));
    commitListEl.appendChild(item);
  });
}

async function selectCommit(commit) {
  // Highlight active.
  document.querySelectorAll('.commit-item').forEach(el => {
    el.classList.toggle('active', el.dataset.hash === commit.hash);
  });
  state.selectedCommit = commit;
  state.selectedSessionIndex = 0;

  // Render commit header in session pane.
  sessionDetailEl.innerHTML = `
    <div class="detail-commit-hash">${escHtml(commit.short_hash)} &middot; ${escHtml(new Date(commit.timestamp).toLocaleString('ja-JP'))}</div>
    <div class="detail-commit-subject">${escHtml(commit.subject)}</div>
    ${commit.attribution ? `
    <div class="detail-section">
      <div class="detail-label">Attribution</div>
      <div class="detail-value" style="color:var(--green)">${escHtml(commit.attribution)}</div>
    </div>` : ''}
  `;

  if (!commit.checkpoint_id) {
    sessionDetailEl.innerHTML += '<div class="empty-state" style="margin-top:20px">No AI session recorded for this commit</div>';
    transcriptEl.innerHTML = '<div class="empty-state">No session</div>';
    sessionTabsEl.innerHTML = '';
    return;
  }

  sessionDetailEl.innerHTML += '<div class="loading">Loading session...</div>';
  transcriptEl.innerHTML = '<div class="loading">Loading transcript...</div>';

  try {
    const session = await apiFetch(`/api/session/${encodeURIComponent(commit.checkpoint_id)}`);
    state.session = session;
    renderSessionDetail(commit, session);
    renderSessionTabs(session);
    await loadTranscript(commit.checkpoint_id, 0);
  } catch (err) {
    sessionDetailEl.innerHTML += `<div class="empty-state" style="color:var(--red)">Error: ${escHtml(err.message)}</div>`;
    transcriptEl.innerHTML = '<div class="empty-state" style="color:var(--red)">Failed to load</div>';
  }
}

/* ─── Session detail ─────────────────────────────────────────────────────── */
function renderSessionDetail(commit, session) {
  // Collect agents from session details.
  const agents = [...new Set(
    (session.sessions || [])
      .map(s => s.metadata?.agent)
      .filter(Boolean)
  )];

  sessionDetailEl.innerHTML = `
    <div class="detail-commit-hash">${escHtml(commit.short_hash)} &middot; ${escHtml(new Date(commit.timestamp).toLocaleString('ja-JP'))}</div>
    <div class="detail-commit-subject">${escHtml(commit.subject)}</div>

    ${commit.attribution ? `
    <div class="detail-section">
      <div class="detail-label">Attribution</div>
      <div class="detail-value" style="color:var(--green)">${escHtml(commit.attribution)}</div>
    </div>` : ''}

    <div class="detail-section">
      <div class="detail-label">Checkpoint</div>
      <div class="detail-value"><span style="font-family:var(--font-mono);font-size:11px">${escHtml(session.checkpoint_id)}</span></div>
    </div>

    <div class="detail-section" style="display:flex;gap:6px;flex-wrap:wrap">
      ${session.strategy ? `<span class="tag strategy">${escHtml(session.strategy)}</span>` : ''}
      ${agents.map(a => `<span class="tag agent">${escHtml(a)}</span>`).join('')}
    </div>

    ${session.files_touched && session.files_touched.length > 0 ? `
    <div class="detail-section">
      <div class="detail-label">Files touched (${session.files_touched.length})</div>
      <ul class="files-list">
        ${session.files_touched.map(f => `<li title="${escHtml(f)}">${escHtml(f)}</li>`).join('')}
      </ul>
    </div>` : ''}

    ${session.token_usage ? renderTokenUsage(session.token_usage) : ''}

    ${session.sessions && session.sessions.length > 0 ? `
    <div class="detail-section">
      <div class="detail-label">Sessions (${session.sessions.length})</div>
      <div class="session-list">
        ${session.sessions.map((s, i) => `
          <div class="session-entry ${i === state.selectedSessionIndex ? 'active' : ''}" data-idx="${i}">
            <div class="session-entry-id">${escHtml(s.metadata?.session_id || 'session ' + i)}</div>
            ${s.prompt ? `<div class="session-entry-prompt">${escHtml(s.prompt.trim())}</div>` : ''}
          </div>
        `).join('')}
      </div>
    </div>` : ''}
  `;

  // Click session entries to switch transcript.
  sessionDetailEl.querySelectorAll('.session-entry').forEach(el => {
    el.addEventListener('click', async () => {
      const idx = parseInt(el.dataset.idx, 10);
      state.selectedSessionIndex = idx;
      sessionDetailEl.querySelectorAll('.session-entry').forEach(e => {
        e.classList.toggle('active', parseInt(e.dataset.idx, 10) === idx);
      });
      sessionTabsEl.querySelectorAll('.tab-btn').forEach(t => {
        t.classList.toggle('active', parseInt(t.dataset.idx, 10) === idx);
      });
      transcriptEl.innerHTML = '<div class="loading">Loading...</div>';
      await loadTranscript(session.checkpoint_id, idx);
    });
  });
}

function renderTokenUsage(usage) {
  const fmt = n => n > 0 ? n.toLocaleString() : '-';
  return `
    <div class="detail-section">
      <div class="detail-label">Token usage</div>
      <div class="token-grid">
        <div class="token-item">
          <div class="token-item-label">Input</div>
          <div class="token-item-value">${fmt(usage.input_tokens)}</div>
        </div>
        <div class="token-item">
          <div class="token-item-label">Output</div>
          <div class="token-item-value">${fmt(usage.output_tokens)}</div>
        </div>
        ${usage.cache_read_tokens > 0 ? `
        <div class="token-item">
          <div class="token-item-label">Cache read</div>
          <div class="token-item-value">${fmt(usage.cache_read_tokens)}</div>
        </div>` : ''}
        ${usage.api_call_count > 0 ? `
        <div class="token-item">
          <div class="token-item-label">API calls</div>
          <div class="token-item-value">${fmt(usage.api_call_count)}</div>
        </div>` : ''}
      </div>
    </div>
  `;
}

/* ─── Session tabs ───────────────────────────────────────────────────────── */
function renderSessionTabs(session) {
  sessionTabsEl.innerHTML = '';
  const count = session.sessions ? session.sessions.length : 1;
  if (count <= 1) return;

  for (let i = 0; i < count; i++) {
    const btn = document.createElement('button');
    btn.className = 'tab-btn' + (i === 0 ? ' active' : '');
    btn.dataset.idx = i;
    btn.textContent = `Session ${i + 1}`;
    btn.addEventListener('click', async () => {
      state.selectedSessionIndex = i;
      sessionTabsEl.querySelectorAll('.tab-btn').forEach(t => t.classList.toggle('active', t === btn));
      transcriptEl.innerHTML = '<div class="loading">Loading...</div>';
      await loadTranscript(session.checkpoint_id, i);
    });
    sessionTabsEl.appendChild(btn);
  }
}

/* ─── Transcript ─────────────────────────────────────────────────────────── */
async function loadTranscript(checkpointId, sessionIndex) {
  try {
    const data = await apiFetch(`/api/transcript/${encodeURIComponent(checkpointId)}/${sessionIndex}`);
    renderTranscript(data);
  } catch (err) {
    transcriptEl.innerHTML = `<div class="empty-state" style="color:var(--red)">Error: ${escHtml(err.message)}</div>`;
  }
}

function renderTranscript(data) {
  transcriptEl.innerHTML = '';
  const messages = data.messages || [];

  if (messages.length === 0) {
    transcriptEl.innerHTML = '<div class="empty-state">No messages in transcript</div>';
    return;
  }

  // Group consecutive tool messages for cleaner display.
  messages.forEach(msg => {
    const el = renderMessage(msg);
    if (el) transcriptEl.appendChild(el);
  });

  const note = document.createElement('div');
  note.className = 'empty-state filter-empty-note hidden';
  note.id = 'filter-empty-note';
  note.textContent = 'All messages are hidden by the current filter.';
  transcriptEl.appendChild(note);

  applyTranscriptFilter();
}

function msgCategory(msg) {
  if (msg.role === 'user') return 'user';
  if (msg.role === 'assistant') return 'agent';
  if (msg.role === 'tool') return msg.tool_name === 'result' ? 'result' : 'tool-call';
  return 'other'; // system / raw
}

function applyTranscriptFilter() {
  const checked = new Set(
    Array.from(filterMenuEl.querySelectorAll('input[type=checkbox]:checked')).map(cb => cb.value)
  );
  let anyVisible = false;
  transcriptEl.querySelectorAll('.msg').forEach(el => {
    const visible = checked.has(el.dataset.category);
    el.classList.toggle('hidden', !visible);
    if (visible) anyVisible = true;
  });

  const note = $('filter-empty-note');
  if (note) note.classList.toggle('hidden', anyVisible);
}

function renderMessage(msg) {
  const div = document.createElement('div');
  div.className = `msg ${msg.role}`;
  div.dataset.category = msgCategory(msg);

  if (msg.role === 'tool') {
    const toolLabel = msg.tool_name === 'result' ? 'Tool Result' : `Tool: ${msg.tool_name}`;
    div.innerHTML = `<div class="msg-role tool"><span class="tool-header">${escHtml(toolLabel)}</span></div>`;

    const body = document.createElement('div');
    body.className = 'msg-body';

    let content = '';
    if (msg.tool_input) {
      content += typeof msg.tool_input === 'string' ? msg.tool_input : JSON.stringify(msg.tool_input, null, 2);
    }
    if (msg.tool_result) {
      if (content) content += '\n\n─── Result ───\n';
      content += msg.tool_result;
    }
    body.textContent = content;

    if (msg.is_collapsible && content.length > 400) {
      body.classList.add('collapsed');
      body.addEventListener('click', () => {
        body.classList.toggle('collapsed');
      });
    }
    div.appendChild(body);
    return div;
  }

  // user / assistant / system / raw
  const roleLabel = { user: 'User', assistant: 'Agent', system: 'System', raw: 'Raw' }[msg.role] || msg.role;
  div.innerHTML = `<div class="msg-role ${msg.role}">${escHtml(roleLabel)}</div>`;
  if (msg.content) {
    const body = document.createElement('div');
    body.className = 'msg-body';
    body.textContent = msg.content;
    div.appendChild(body);
  }
  return div;
}

/* ─── Diff ───────────────────────────────────────────────────────────────── */
async function loadDiff(hash) {
  diffViewEl.innerHTML = '<div class="loading">Loading diff...</div>';
  try {
    const data = await apiFetch(`/api/diff/${encodeURIComponent(hash)}`);
    renderDiff(data.diff);
  } catch (err) {
    diffViewEl.innerHTML = `<div class="empty-state" style="color:var(--red)">Error: ${escHtml(err.message)}</div>`;
  }
}

function renderDiff(diffText) {
  if (!diffText || diffText.trim() === '') {
    diffViewEl.innerHTML = '<div class="empty-state">No changes in this commit</div>';
    return;
  }

  diffViewEl.innerHTML = '';
  const lines = diffText.split('\n');

  let fileBlock = null;
  let fileBodyEl = null;
  let hasVisibleLines = false;

  const flushFile = () => {
    if (fileBlock && hasVisibleLines) diffViewEl.appendChild(fileBlock);
    fileBlock = null;
    fileBodyEl = null;
    hasVisibleLines = false;
  };

  const startFile = (label) => {
    fileBlock = document.createElement('div');
    fileBlock.className = 'diff-msg';

    const role = document.createElement('div');
    role.className = 'msg-role diff-file-label';
    role.textContent = label;
    fileBlock.appendChild(role);

    fileBodyEl = document.createElement('div');
    fileBodyEl.className = 'msg-body diff-msg-body collapsed';
    fileBlock.appendChild(fileBodyEl);

    const currentBodyEl = fileBodyEl;
    currentBodyEl.addEventListener('click', () => {
      currentBodyEl.classList.toggle('collapsed');
    });
  };

  const appendLine = (className, text) => {
    if (!fileBodyEl) return;
    const lineEl = document.createElement('div');
    lineEl.className = `diff-line ${className}`;
    lineEl.textContent = text;
    fileBodyEl.appendChild(lineEl);
    hasVisibleLines = true;
  };

  lines.forEach(line => {
    if (line.startsWith('diff --git')) {
      flushFile();
      const m = line.match(/diff --git a\/(.+?) b\/(.+)/);
      startFile(m ? m[2] : line);
      return;
    }

    if (!fileBlock || !fileBodyEl) return;

    if (line.startsWith('@@')) {
      appendLine('diff-line-hunk', line);
    } else if (line.startsWith('+') && !line.startsWith('+++ ')) {
      appendLine('diff-line-add', line);
    } else if (line.startsWith('-') && !line.startsWith('--- ')) {
      appendLine('diff-line-del', line);
    } else if (line.startsWith(' ')) {
      appendLine('diff-line-ctx', line);
    }
  });

  flushFile();

  if (diffViewEl.children.length === 0) {
    diffViewEl.innerHTML = '<div class="empty-state">No changes in this commit</div>';
  }
}

/* ─── Utilities ──────────────────────────────────────────────────────────── */
function escHtml(str) {
  if (!str) return '';
  return String(str)
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;');
}

/* ─── Boot ───────────────────────────────────────────────────────────────── */
document.addEventListener('DOMContentLoaded', init);
