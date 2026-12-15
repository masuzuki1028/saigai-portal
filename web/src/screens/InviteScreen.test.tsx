import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { AuthProvider } from "@/lib/auth/AuthProvider";
import { pendingInvite } from "@/lib/family/pendingInvite";
import { db, loadScenario } from "@/mocks/db";
import { EXPIRED_INVITE } from "@/mocks/fixtures";
import { renderLoggedIn } from "@/test/render";
import { router } from "../../vitest.setup";

import { InviteScreen } from "./InviteScreen";
import { JoinFamilyScreen } from "./JoinFamilyScreen";
import { LoginScreen } from "./LoginScreen";

const TOKEN = "A".repeat(20) + "b_-" + "9".repeat(20);

afterEach(() => window.history.replaceState(null, "", "/"));

describe("InviteScreen（/invite#<token>）", () => {
  it("トークンを URL から消して sessionStorage に移し、ログインのあとで参加の確認に進む", async () => {
    loadScenario("normal");
    window.history.replaceState(null, "", `/invite#${TOKEN}`);
    render(
      <AuthProvider>
        <InviteScreen />
      </AuthProvider>,
    );
    expect(await screen.findByRole("link", { name: "ログインして参加する" })).toHaveAttribute("href", "/login");
    expect(window.location.hash).toBe("");
    expect(pendingInvite()).toBe(TOKEN);

    // ログイン画面からは、ホームではなく参加の確認に進む
    render(
      <AuthProvider>
        <LoginScreen />
      </AuthProvider>,
    );
    await userEvent.click(screen.getByRole("button", { name: /alice/ }));
    await waitFor(() => expect(router.replace).toHaveBeenCalledWith("/app/family/join"));
  });

  it("ログイン中なら、そのまま参加の確認に進む", async () => {
    window.history.replaceState(null, "", `/invite#${TOKEN}`);
    renderLoggedIn(<InviteScreen />);
    await waitFor(() => expect(router.replace).toHaveBeenCalledWith("/app/family/join"));
  });

  it("形の違うトークンは受け取らない", async () => {
    window.history.replaceState(null, "", "/invite#short");
    render(
      <AuthProvider>
        <InviteScreen />
      </AuthProvider>,
    );
    expect(await screen.findByRole("alert")).toHaveTextContent("招待リンクが正しくありません");
    expect(pendingInvite()).toBeNull();
  });
});

describe("JoinFamilyScreen", () => {
  it("参加すると家族の画面に移り、トークンを消す", async () => {
    window.sessionStorage.setItem("saigai.pendingInvite", TOKEN);
    renderLoggedIn(<JoinFamilyScreen />);
    await userEvent.click(screen.getByRole("button", { name: "参加する" }));
    await waitFor(() => expect(router.replace).toHaveBeenCalledWith("/app/family"));
    expect(db.family?.role).toBe("member");
    expect(pendingInvite()).toBeNull();
  });

  it("使えない招待はエラーを表示し、トークンを消す", async () => {
    window.sessionStorage.setItem("saigai.pendingInvite", EXPIRED_INVITE);
    renderLoggedIn(<JoinFamilyScreen />);
    await userEvent.click(screen.getByRole("button", { name: "参加する" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("この招待は使えません");
    expect(db.family).toBeNull();
    expect(pendingInvite()).toBeNull();
  });

  it("参加しないを選ぶと、トークンを消してホームに戻る", async () => {
    window.sessionStorage.setItem("saigai.pendingInvite", TOKEN);
    renderLoggedIn(<JoinFamilyScreen />);
    await userEvent.click(screen.getByRole("button", { name: "参加しない" }));
    expect(router.replace).toHaveBeenCalledWith("/app");
    expect(pendingInvite()).toBeNull();
  });

  it("招待がなければ案内を表示する", async () => {
    renderLoggedIn(<JoinFamilyScreen />);
    expect(await screen.findByRole("alert")).toHaveTextContent("招待が見つかりません");
  });
});
