import { expect, test } from "@playwright/test";

for (const width of [390, 1240]) {
  test(`open a read-only draft and inspect the canvas at ${width}px`, async ({
    page,
  }) => {
    const draft = { name: "Short clip", workflow_id: "draft-1", revision: 2 };
    const commands: string[] = [];
    await page.setViewportSize({ width, height: 800 });
    await page.route("**/api/session", (route) =>
      route.fulfill({ json: { owner: "reader", read_only: true } }),
    );
    await page.route("**/api/catalog", async (route) => {
      const { name } = route.request().postDataJSON();
      commands.push(name);
      const fixtures: Record<string, unknown> = {
        list_definitions: { items: [] },
        list_workflow_drafts: { items: [draft] },
        get_workflow_draft: {
          ...draft,
          nodes: [
            { key: "step_1", inputs: [] },
            { key: "step_2", inputs: [] },
          ],
        },
      };
      await route.fulfill({ json: { data: fixtures[name] } });
    });
    await page.goto("/");
    await page.getByRole("button", { name: /Short clip/ }).click();
    const step = page.getByRole("button", { name: "选择节点 step_2" });
    await step.click();
    await expect(step).toHaveAttribute("aria-pressed", "true");
    await expect(page.getByRole("button", { name: "保存草稿" })).toHaveCount(0);
    expect(
      (await page.getByTestId("workflow-canvas").boundingBox())?.height,
    ).toBeGreaterThan(240);
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBeLessThanOrEqual(width);
    expect(commands.sort()).toEqual([
      "get_workflow_draft",
      "list_definitions",
      "list_workflow_drafts",
    ]);
  });
}

test("publish an interactive image signature on a dedicated device queue", async ({
  page,
}) => {
  const definition = {
    definition_id: "01234567-9abc-4def-8000-abcdef012345",
    key: "photo",
  };
  const published: unknown[] = [];
  await page.route("**/api/session", (route) =>
    route.fulfill({
      json: {
        owner: "author",
        read_only: false,
        write_operations: ["publish_workflow_capability"],
      },
    }),
  );
  await page.route("**/api/catalog", async (route) => {
    const { name, input, request_key } = route.request().postDataJSON();
    if (name === "publish_workflow_capability") {
      expect(request_key).toBeTruthy();
      const data = { ...input, output: "image" };
      published.push(data);
      await route.fulfill({ json: { data } });
      return;
    }
    const items =
      name === "list_definitions"
        ? [definition]
        : name === "list_workflow_capabilities"
          ? published
          : [];
    await route.fulfill({ json: { data: { items } } });
  });
  await page.goto("/");
  await page.getByRole("button", { name: "生成方式", exact: true }).click();
  await page.locator("summary").filter({ hasText: "发布设备能力" }).click();
  const form = page
    .locator("form")
    .filter({ has: page.locator('input[name="device"]') });
  await form.getByLabel("执行方式").selectOption("interactive");
  await expect(form.locator('input[name="ports"]')).toHaveCount(0);
  await form.getByLabel("能力标识").fill("chatgpt.image");
  await form.getByLabel("设备名").fill("chatgpt");
  await form
    .locator('select[name="definition"]')
    .selectOption(definition.definition_id);
  await form.getByRole("button", { name: "发布设备能力" }).click();
  await expect(
    page.locator(".wf-hit").filter({ hasText: "chatgpt.image" }),
  ).toContainText("交互式生图");
  expect(published).toEqual([
    {
      key: "chatgpt.image",
      definition_id: definition.definition_id,
      binding: "pull:chatgpt",
      interactive_image: true,
      ports: ["images"],
      output: "image",
    },
  ]);
});
