import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { db } from "@/mocks/db";
import { renderLoggedIn } from "@/test/render";

import { FamilyScreen, memberLabels } from "./FamilyScreen";

describe("FamilyScreen（家族に入っていない）", () => {
  it("家族を作ると、自分が管理者になり招待できるようになる", async () => {
    renderLoggedIn(<FamilyScreen />, "normal");
    await userEvent.click(await screen.findByRole("button", { name: "家族を作る" }));
    expect(screen.getByRole("alert")).toHaveTextContent("1〜20文字");

    await userEvent.type(screen.getByRole("textbox", { name: "家族の名前" }), "山田家");
    await userEvent.click(screen.getByRole("button", { name: "家族を作る" }));
    expect(await screen.findByRole("heading", { name: "山田家" })).toBeInTheDocument();
    const members = screen.getByRole("list", { name: "メンバー" });
    expect(members).toHaveTextContent("メンバー1（あなた）");
    expect(members).toHaveTextContent("管理者");
    expect(screen.getByRole("button", { name: "招待リンクを作る" })).toBeInTheDocument();
    expect(db.family?.role).toBe("owner");
  });
});

describe("FamilyScreen（管理者）", () => {
  it("メンバーは家族に見せる名前で表示し、名前がない人は番号で表示する（メールアドレスは出さない）", async () => {
    renderLoggedIn(<FamilyScreen />, "family");
    const members = await screen.findByRole("list", { name: "メンバー" });
    const rows = within(members).getAllByRole("listitem");
    expect(rows.map((r) => r.textContent)).toEqual([
      expect.stringContaining("たろう（あなた）管理者"),
      expect.stringContaining("花子メンバー"),
      expect.stringContaining("メンバー1メンバー"),
    ]);
    expect(screen.getByText(/メンバー 3\/10人・家族の地点 2\/5件/)).toBeInTheDocument();
    expect(screen.queryByText(/@/)).not.toBeInTheDocument();
  });

  it("招待リンクを作ると、トークンをフラグメントに置いた URL を表示する", async () => {
    renderLoggedIn(<FamilyScreen />, "family");
    await userEvent.click(await screen.findByRole("button", { name: "招待リンクを作る" }));
    const link = await screen.findByRole("textbox", { name: /招待リンク/ });
    const url = new URL((link as HTMLInputElement).value);
    expect(url.origin).toBe(window.location.origin);
    expect(url.pathname).toBe("/invite");
    expect(url.search).toBe("");
    expect(url.hash).toMatch(/^#[A-Za-z0-9_-]{43}$/);
    expect(db.invites.size).toBe(1);
  });

  it("名前を変えられる", async () => {
    renderLoggedIn(<FamilyScreen />, "family");
    await userEvent.click(await screen.findByRole("button", { name: "名前を変える" }));
    const input = screen.getByRole("textbox", { name: "家族の名前" });
    await userEvent.clear(input);
    await userEvent.type(input, "やまだ");
    await userEvent.click(screen.getByRole("button", { name: "保存" }));
    expect(await screen.findByRole("heading", { name: "やまだ" })).toBeInTheDocument();
    expect(db.family?.name).toBe("やまだ");
  });

  it("ほかのメンバーを外せる。自分は外せない", async () => {
    vi.spyOn(window, "confirm").mockReturnValue(true);
    renderLoggedIn(<FamilyScreen />, "family");
    await screen.findByRole("list", { name: "メンバー" });
    expect(screen.queryByRole("button", { name: /たろう さんを外す/ })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "花子 さんを外す" }));
    await waitFor(() => expect(screen.getByRole("list", { name: "メンバー" })).not.toHaveTextContent("花子"));
    expect(db.family?.members).toHaveLength(2);
  });

  it("確認の文字列を入れると家族を削除でき、家族の地点も消える", async () => {
    renderLoggedIn(<FamilyScreen />, "family");
    await userEvent.click(await screen.findByRole("button", { name: "家族を削除する" }));
    expect(screen.getByRole("alert")).toHaveTextContent("「削除」と入力してください");
    expect(db.family).not.toBeNull();

    await userEvent.type(screen.getByRole("textbox", { name: /「削除」と入力/ }), "削除");
    await userEvent.click(screen.getByRole("button", { name: "家族を削除する" }));
    expect(await screen.findByRole("status")).toHaveTextContent("家族を削除しました");
    expect(db.family).toBeNull();
    expect([...db.locations.values()].map((l) => l.name)).toEqual(["自宅"]);
    expect(screen.getByRole("button", { name: "家族を作る" })).toBeInTheDocument();
  });
});

describe("FamilyScreen（メンバー）", () => {
  it("管理者の操作は出さず、家族から抜けられる", async () => {
    vi.spyOn(window, "confirm").mockReturnValue(true);
    renderLoggedIn(<FamilyScreen />, "family");
    db.family!.role = "member";
    await screen.findByRole("list", { name: "メンバー" });
    expect(screen.queryByRole("button", { name: "招待リンクを作る" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "名前を変える" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /さんを外す/ })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "家族を削除する" })).not.toBeInTheDocument();

    await userEvent.click(screen.getByRole("button", { name: "家族から抜ける" }));
    expect(await screen.findByRole("status")).toHaveTextContent("家族から抜けました");
    expect(db.family).toBeNull();
  });
});

describe("memberLabels", () => {
  it("名前のない人だけに、順に番号を付ける", () => {
    const m = (memberId: string, displayName?: string) => ({ memberId, displayName, role: "member" as const, isMe: false, joinedAt: "" });
    expect([...memberLabels([m("a"), m("b", "花子"), m("c")]).values()]).toEqual(["メンバー1", "花子", "メンバー2"]);
  });
});
