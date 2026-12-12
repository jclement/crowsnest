// The demo normally disables Connect. Give the real frame a simulated laptop
// here so the same flow is exercised on desktop and both phone browsers.
import { expect, expectAccessible, isPhone, test } from "../support/fixtures";

test("pair a computer and see the remapped port", async ({page}, info) => {
  let paired = false;
  await page.route("**/api/v1/auth/me", async (route) => {
    const response = await route.fetch();
    const json = await response.json();
    json.data.features.connect = true;
    await route.fulfill({response, json});
  });
  await page.route("**/api/v1/connect/*", async (route) => {
    if (route.request().method() === "POST") {
      expect(route.request().postDataJSON()).toEqual({action:"pair",code:"123456abcdef"});
      paired = true;
    }
    await route.fulfill({json: {data:{ online:paired, name:paired?"Studio":"", services:paired?"Prompts via terminal":"", ports:paired?[{port:5173,local:5181,name:"UI"}]:[],fallback:false}}});
  });
  await page.goto("/");
  if (isPhone(info)) {
    await page.getByRole("button",{name:"Account",exact:true}).click();
    await page.getByRole("menuitem",{name:"Connect computer"}).click();
  } else await page.getByRole("button",{name:"Connect computer"}).click();
  const sheet=page.getByRole("dialog",{name:"Connect computer"});
  await expect(sheet.getByRole("button",{name:"Copy one-time command"})).toBeVisible();
  await expectAccessible(page,info,"Connect");
  await sheet.getByText("Use a pairing code instead").click();
  await sheet.getByRole("textbox",{name:/Enter the code/}).fill("123456abcdef");
  await sheet.getByRole("button",{name:"Connect",exact:true}).click();
  await expect(sheet).toHaveCount(0);
  const confirmation = page.getByRole("status").filter({hasText:"Connected to Studio"});
  await expect(confirmation).toBeVisible();
  await confirmation.getByRole("button",{name:"Manage ports"}).click();
  await expect(sheet.getByText("UI",{exact:true})).toBeVisible();
  await sheet.getByText("Commands for host terminals").click();
  await expect(sheet.getByText("crow send report.pdf")).toBeVisible();
  await expect(sheet.getByText("5173 → 127.0.0.1:5181")).toBeVisible();
  expect(await sheet.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true);
  await sheet.getByRole("button",{name:"Close"}).click();
  await expect(sheet).toHaveCount(0);
});
