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
