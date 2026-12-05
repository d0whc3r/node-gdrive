// Copy buttons on code blocks, and the job switcher. Without script, every panel shows in order.
(() => {
  const status = document.getElementById('copy-status');

  const copyText = async (text) => {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text);
      return;
    }
    const area = document.createElement('textarea');
    area.value = text;
    area.setAttribute('readonly', '');
    area.style.position = 'absolute';
    area.style.left = '-9999px';
    document.body.append(area);
    area.select();
    const ok = document.execCommand('copy');
    area.remove();
    if (!ok) throw new Error('copy failed');
  };

  document.querySelectorAll('pre.code:not(.code--out)').forEach((pre) => {
    const button = document.createElement('button');
    button.type = 'button';
    button.className = 'copy';
    button.textContent = 'Copy';
    button.setAttribute('aria-label', 'Copy command');
    let timer;
    button.addEventListener('click', async () => {
      clearTimeout(timer);
      try {
        await copyText(pre.querySelector('code').textContent);
        button.textContent = 'Copied';
        button.dataset.state = 'done';
        status.textContent = 'Command copied to the clipboard.';
      } catch {
        button.textContent = 'Select and copy';
        status.textContent = 'The browser blocked the copy. Select the text and copy it.';
      }
      timer = setTimeout(() => {
        button.textContent = 'Copy';
        delete button.dataset.state;
        status.textContent = '';
      }, 2000);
    });
    const box = document.createElement('div');
    box.className = 'codebox';
    pre.replaceWith(box);
    box.append(pre, button);
  });

  document.querySelectorAll('[data-switch]').forEach((root) => {
    const tabs = [...root.querySelectorAll('[role="tab"]')];
    const panels = tabs.map((tab) => document.getElementById(tab.getAttribute('aria-controls')));
    const select = (index, focus) => {
      tabs.forEach((tab, i) => {
        const on = i === index;
        tab.setAttribute('aria-selected', String(on));
        tab.tabIndex = on ? 0 : -1;
        panels[i].hidden = !on;
      });
      if (focus) tabs[index].focus();
    };
    root.querySelector('[role="tablist"]').hidden = false;
    root.classList.add('is-live');
    panels.forEach((panel) => {
      panel.tabIndex = 0;
      const title = panel.querySelector('h3');
      if (title) title.classList.add('visually-hidden');
    });
    tabs.forEach((tab, i) => {
      tab.addEventListener('click', () => select(i, false));
      tab.addEventListener('keydown', (event) => {
        const last = tabs.length - 1;
        const next = { ArrowRight: i === last ? 0 : i + 1, ArrowLeft: i === 0 ? last : i - 1, Home: 0, End: last }[event.key];
        if (next === undefined) return;
        event.preventDefault();
        select(next, true);
      });
    });
    // Hold the height of the tallest panel, so the page below does not jump when the tab changes.
    const holdHeight = () => {
      root.style.minHeight = '';
      const shown = panels.map((panel) => panel.hidden);
      panels.forEach((panel) => { panel.hidden = false; });
      const tallest = Math.max(...panels.map((panel) => panel.offsetHeight));
      const list = root.querySelector('[role="tablist"]');
      const tabsHeight = list.offsetHeight + parseFloat(getComputedStyle(list).marginBottom);
      panels.forEach((panel, i) => { panel.hidden = shown[i]; });
      root.style.minHeight = `${tallest + tabsHeight}px`;
    };
    select(0, false);
    holdHeight();
    window.addEventListener('resize', holdHeight);
  });

  // Scroll areas are tab stops only when they overflow, so keyboard users can scroll them.
  const syncScrollable = () => {
    document.querySelectorAll('.table-scroll, pre.code').forEach((el) => {
      if (el.closest('[hidden]')) return;
      if (el.scrollWidth > el.clientWidth + 1) {
        el.tabIndex = 0;
        if (el.matches('pre') && !el.hasAttribute('aria-label') && !el.hasAttribute('aria-labelledby')) {
          el.setAttribute('role', 'region');
          el.setAttribute('aria-label', el.classList.contains('code--out') ? 'Output' : 'Command');
        }
      } else {
        el.removeAttribute('tabindex');
      }
    });
  };
  syncScrollable();
  window.addEventListener('resize', syncScrollable);
  document.querySelectorAll('[role="tab"]').forEach((tab) => tab.addEventListener('click', syncScrollable));
})();
