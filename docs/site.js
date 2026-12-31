(() => {
  const storageKey = "gocal-theme";
  const root = document.documentElement;

  function resolveInitialTheme() {
    try {
      const saved = window.localStorage.getItem(storageKey);
      if (saved === "light" || saved === "dark") {
        return saved;
      }
    } catch (_) {
      return "dark";
    }
    return "dark";
  }

  function applyTheme(theme) {
    root.setAttribute("data-theme", theme);
    const btn = document.getElementById("theme-toggle");
    const label = document.getElementById("theme-label");
    if (!btn) {
      return;
    }
    const isLight = theme === "light";
    btn.setAttribute("aria-pressed", String(isLight));
    btn.setAttribute("aria-label", isLight ? "Switch to dark theme" : "Switch to light theme");
    if (label) {
      label.textContent = isLight ? "Dark" : "Light";
    }
  }

  function initTheme() {
    applyTheme(resolveInitialTheme());
    const btn = document.getElementById("theme-toggle");
    if (!btn) {
      return;
    }
    btn.addEventListener("click", () => {
      const next = root.getAttribute("data-theme") === "light" ? "dark" : "light";
      applyTheme(next);
      try {
        window.localStorage.setItem(storageKey, next);
      } catch (_) {
        return;
      }
    });
  }

  function wireTablist(selector, onSelect) {
    const tabs = Array.from(document.querySelectorAll(selector));
    if (tabs.length === 0) {
      return;
    }
    function activate(target, moveFocus) {
      tabs.forEach((tab) => {
        const selected = tab === target;
        tab.setAttribute("aria-selected", String(selected));
        tab.setAttribute("tabindex", selected ? "0" : "-1");
      });
      if (moveFocus) {
        target.focus();
      }
      onSelect(target);
    }
    tabs.forEach((tab, idx) => {
      tab.addEventListener("click", () => activate(tab, false));
      tab.addEventListener("keydown", (ev) => {
        if (ev.key === "ArrowRight") {
          ev.preventDefault();
          activate(tabs[(idx + 1) % tabs.length], true);
        } else if (ev.key === "ArrowLeft") {
          ev.preventDefault();
          activate(tabs[(idx - 1 + tabs.length) % tabs.length], true);
        } else if (ev.key === "Home") {
          ev.preventDefault();
          activate(tabs[0], true);
        } else if (ev.key === "End") {
          ev.preventDefault();
          activate(tabs[tabs.length - 1], true);
        }
      });
    });
  }

  function initInstallPanel() {
    const cmdEl = document.getElementById("cmd-text");
    const copyBtn = document.getElementById("copy-btn");
    const copyLabel = document.getElementById("copy-label");
    const statusEl = document.getElementById("copy-status");
    if (!cmdEl || !copyBtn) {
      return;
    }
    const base = "https://raw.githubusercontent.com/sub0xdai/gocal-tui/master";
    const cmds = {
      curl: "curl -fsSL " + base + "/install.sh | bash",
      go: "go install github.com/sub0xdai/gocal-tui/cmd/gocal@latest"
    };
    let current = cmds.curl;
    cmdEl.textContent = current;
    wireTablist("[data-cmd]", (tab) => {
      current = cmds[tab.dataset.cmd] || cmds.curl;
      cmdEl.textContent = current;
    });
    copyBtn.addEventListener("click", () => {
      if (!navigator.clipboard) {
        return;
      }
      navigator.clipboard.writeText(current).then(() => {
        if (copyLabel) {
          copyLabel.textContent = "Copied";
        }
        if (statusEl) {
          statusEl.textContent = "Install command copied to clipboard.";
        }
        window.setTimeout(() => {
          if (copyLabel) {
            copyLabel.textContent = "Copy";
          }
        }, 1600);
      });
    });
  }

  function initStagePanel() {
    const imgEl = document.getElementById("shot-img");
    if (!imgEl) {
      return;
    }
    const shots = {
      agenda: {
        src: "./screenshots/agenda.png",
        alt: "gocal-tui Day view"
      },
      week: {
        src: "./screenshots/week.png",
        alt: "gocal-tui Week view"
      },
      month: {
        src: "./screenshots/month.png",
        alt: "gocal-tui Month view"
      }
    };
    wireTablist("[data-shot]", (tab) => {
      const entry = shots[tab.dataset.shot] || shots.agenda;
      imgEl.src = entry.src;
      imgEl.alt = entry.alt;
    });
  }

  initTheme();
  initInstallPanel();
  initStagePanel();
})();
