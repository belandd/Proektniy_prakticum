// Runs only with the reviewui build tag against the temporary Go test server.
const { JSDOM } = require("jsdom");
const assert = require("node:assert/strict");
const base = process.argv[2];
assert.match(base, /^http:\/\/127\.0\.0\.1:\d+$/);

async function run() {
  const login = await fetch(base + "/login", {
    method: "POST",
    redirect: "manual",
    body: new URLSearchParams({
      login: "review-test",
      password: "review-test-pass",
    }),
  });
  const cookie = login.headers
    .getSetCookie()
    .map((v) => v.split(";")[0])
    .join("; ");
  const req = (path, opts = {}) => {
    const target = new URL(path, base);
    assert.equal(target.origin, base);
    return fetch(target, { ...opts, headers: { ...opts.headers, cookie } });
  };
  const page = await req("/projects/1/graph");
  assert.equal(page.status, 200);
  const dom = new JSDOM(await page.text(), {
    url: page.url,
    runScripts: "outside-only",
  });
  const w = dom.window,
    d = w.document;
  try {
    w.fetch = req;
    w.confirm = () => true;
    w.scrollTo = () => {};
    w.TextDecoder = TextDecoder;
    w.HTMLDialogElement.prototype.showModal = function () {
      this.open = true;
    };
    w.HTMLDialogElement.prototype.close = function () {
      this.open = false;
      this.dispatchEvent(new w.Event("close"));
    };
    for (const script of d.querySelectorAll("script[src]")) {
      if (!/\/(reviews|pulls)\.js/.test(script.src)) continue;
      const res = await req(script.src);
      assert.equal(res.status, 200);
      w.eval(await res.text());
    }
    const root = d.querySelector("#flow");
    const modal = root.querySelector("dialog");
    const list = () => root.querySelector(":scope > .flow-list").textContent;
    const wait = async (test) => {
      const end = Date.now() + 3000;
      while (!test()) {
        if (Date.now() > end) throw Error(root.textContent.slice(-500));
        await new Promise((done) => setTimeout(done, 10));
      }
    };
    const click = async (name, container = modal.open ? modal : root) => {
      const btn = [...container.querySelectorAll("button")].find((b) =>
        b.textContent.trim().startsWith(name),
      );
      assert.ok(
        btn,
        "Missing " + name + " in " + container.textContent.slice(0, 500),
      );
      assert.ok(!btn.disabled);
      await btn.onclick();
      assert.equal(
        root.querySelector(".flow-toast.error")?.textContent,
        undefined,
      );
    };
    const input = (field, value) => {
      field.value = value;
      field.dispatchEvent(new w.Event("input", { bubbles: true }));
    };
    d.querySelector("#reviews > nav button:nth-child(2)").click();
    assert.equal(d.querySelector("#pr-board").hidden, false);
    await wait(() => list().includes("#32"));
    assert.ok(list().indexOf("#32") < list().indexOf("#33"));
    assert.doesNotMatch(list(), /Рекомендации/);
    assert.equal(root.querySelector(".flow-queue article").children.length, 3);
    assert.ok(!list().includes("#34"));
    const search = root.querySelector("input[type=search]");
    input(search, "#33");
    search.form.requestSubmit();
    await wait(() => !list().includes("#32"));
    assert.match(list(), /#33/);
    await click("Проверенные");
    assert.match(list(), /Одобрено/);
    await click("Действующие");
    assert.equal(root.querySelector("input[type=search]").value, "#33");
    await click("Сбросить");
    assert.match(list(), /#32/);
    await click("Разработчики");
    const heading = modal.querySelector(".pr-dialog-header h2");
    assert.equal(heading.textContent, "Разработчики");
    assert.equal(heading.id, modal.getAttribute("aria-labelledby"));
    assert.ok(modal.classList.contains("flow-wide"));
    assert.ok(modal.querySelector(".pr-dialog-header button"));
    assert.ok(!modal.querySelector(".flow-panel").contains(heading));
    assert.equal(modal.querySelectorAll("tbody tr").length, 2);
    assert.equal(modal.querySelectorAll("progress").length, 4);
    const add = modal.querySelector(".flow-team-heading .btn-accent");
    assert.equal(add.textContent, "Добавить");
    await click("Добавить", modal.querySelector(".flow-report"));
    assert.equal(heading.textContent, "Добавить разработчика");
    assert.equal(modal.querySelector("input[type=file]"), null);
    const [name, login] = modal.querySelectorAll("input[required]");
    input(name, "Мария Орлова");
    input(login, "@maria");
    await click("Сохранить");
    assert.equal(heading.textContent, "Разработчики");
    assert.equal(modal.querySelectorAll("tbody tr").length, 3);
    assert.match(
      modal.querySelector(".flow-added").textContent,
      /Мария Орлова@maria/,
    );
    await click("Импортировать CSV");
    const file = modal.querySelector("input[type=file]");
    const csv =
      "name;github_username;telegram_username\nАлександр;alex;@alex\nДубль;ALEX;@duplicate\nКороткая;строка\n";
    Object.defineProperty(file, "files", {
      value: [
        { arrayBuffer: async () => new TextEncoder().encode(csv).buffer },
      ],
    });
    await click("Предпросмотр");
    assert.match(modal.textContent, /Дубликат/);
    assert.match(modal.textContent, /количество полей/);
    await click("Подтвердить импорт");
    await click("Закрыть");
    await click("Настройки");
    assert.ok(!modal.classList.contains("flow-wide"));
    assert.match(heading.textContent, /Настройки/);
    assert.match(modal.textContent, /Рабочее время/);
    await click("Сохранить");
    await click("Назначить проверяющего");
    const trigger = root.querySelector(".flow-picker > button");
    const menu = () => trigger.nextElementSibling;
    assert.ok(!modal.open);
    assert.equal(trigger.getAttribute("aria-expanded"), "true");
    assert.match(menu().textContent, /Александр/);
    assert.equal(menu().querySelectorAll(".flow-choice").length, 1);
    d.dispatchEvent(new w.KeyboardEvent("keydown", { key: "Escape" }));
    assert.equal(menu(), null);
    assert.equal(d.activeElement, trigger);
    await trigger.onclick();
    d.body.click();
    assert.equal(menu(), null);
    await trigger.onclick();
    await trigger.onclick();
    assert.equal(menu(), null);
    await trigger.onclick();
    menu().querySelector("summary").click();
    assert.match(menu().textContent, /компетенции/);
    await click("Назначить @alex", menu());
    await click("На проверке");
    assert.match(list(), /Осталось/);
    assert.match(list(), /Telegram не подключён/);
    await click("Подробнее");
    assert.match(modal.textContent, /Назначен @alex/);
    await click("Закрыть");
    await click("Разработчики");
    const status = modal.querySelector('[aria-label="Статус @alex"]');
    input(status, "vacation");
    status.dispatchEvent(new w.Event("change"));
    assert.match(modal.textContent, /активных ревью/);
    await click("Вернуть PR в очередь");
    await click("Снять назначение");
    await click("Сохранить");
    await click("Действующие");
    assert.doesNotMatch(list(), /Недоступен в срок проверки/);
    await click("Назначить проверяющего");
    assert.match(
      root.querySelector(".flow-menu").textContent,
      /Нет доступных проверяющих/,
    );
    assert.match(
      root.querySelector(".flow-menu").textContent,
      /Недоступен в срок проверки/,
    );
    assert.equal(root.querySelector(".flow-choice"), null);
    assert.ok(!modal.open);
    assert.match(list(), /#32/);
  } finally {
    w.close();
  }
}
run().catch((err) => {
  console.error(err);
  process.exitCode = 1;
});
