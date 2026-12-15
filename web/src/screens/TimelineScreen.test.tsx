import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { db } from "@/mocks/db";
import { IDS } from "@/mocks/fixtures";
import { renderLoggedIn } from "@/test/render";

import { TimelineScreen } from "./TimelineScreen";

describe("TimelineScreen（家族）", () => {
  it("個人の地点を家族と共有できる", async () => {
    vi.spyOn(window, "confirm").mockReturnValue(true);
    renderLoggedIn(<TimelineScreen id={IDS.HOME} />, "family");
    await userEvent.click(await screen.findByRole("button", { name: "家族と共有する" }));
    expect(await screen.findByRole("status")).toHaveTextContent("家族と共有しました");
    expect(db.locations.get(IDS.HOME)?.owner).toBe("family");
    expect(screen.queryByRole("button", { name: "家族と共有する" })).not.toBeInTheDocument();
  });

  it("家族の地点には「家族」のラベルを付け、共有のボタンは出さない", async () => {
    renderLoggedIn(<TimelineScreen id={IDS.PARENTS} />, "family");
    expect(await screen.findByRole("heading", { name: /実家/ })).toBeInTheDocument();
    expect(screen.getByText("家族", { selector: ".owner-label" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "家族と共有する" })).not.toBeInTheDocument();
  });

  it("家族に入っていなければ、共有のボタンを出さない", async () => {
    renderLoggedIn(<TimelineScreen id={IDS.HOME} />, "normal");
    expect(await screen.findByRole("heading", { name: /自宅/ })).toBeInTheDocument();
    await new Promise((r) => setTimeout(r, 0));
    expect(screen.queryByRole("button", { name: "家族と共有する" })).not.toBeInTheDocument();
  });
});
