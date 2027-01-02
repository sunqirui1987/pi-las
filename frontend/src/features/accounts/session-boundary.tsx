"use client";

/** 公开入口独立展示，受保护页面校验账号后再加载工作台和任务中心。 */
import { usePathname, useRouter } from "next/navigation";
import {
  createContext,
  useContext,
  useEffect,
  useState,
  type ReactNode,
} from "react";
import {
  currentAccount,
  watchLogin,
  type Account,
} from "../../adapters/accounts/accounts";
import { ApiError } from "../../adapters/shared/http";
import { Brand } from "../../components/brand";
import { Feedback } from "../../components/feedback";

import { consoleHome, isAdminPath, isPublicPage } from "./console-routes";

/** 共享已登录账号。 */
const AccountContext = createContext<Account | null>(null);

/** 只在已通过会话校验的功能区读取账号。 */
export function useAccount(): Account {
  const account = useContext(AccountContext);
  if (!account) {
    throw new Error("账号上下文仅在已登录工作台可用");
  }
  return account;
}

/** 公开入口不挂载业务浮层，其他页面使用同一会话门。 */
export function SessionBoundary({
  children,
  workspaceOverlay,
}: {
  children: ReactNode;
  workspaceOverlay?: ReactNode;
}) {
  const pathname = usePathname();
  if (isPublicPage(pathname)) {
    return children;
  }
  return (
    <ProtectedWorkspace pathname={pathname}>
      {children}
      {workspaceOverlay}
    </ProtectedWorkspace>
  );
}

/** 校验完成前不挂载业务组件；网络故障允许重试，不误导用户重登。 */
function ProtectedWorkspace({
  children,
  pathname,
}: {
  children: ReactNode;
  pathname: string;
}) {
  const router = useRouter();
  const [account, setAccount] = useState<Account | null>(null);
  const [error, setError] = useState("");
  const [attempt, setAttempt] = useState(0);

  useEffect(
    () =>
      watchLogin(
        () => {
          setAccount(null);
          const next = window.location.pathname + window.location.search;
          router.replace("/login?next=" + encodeURIComponent(next));
        },
        () => {
          setAccount(null);
          setError("");
          setAttempt((value) => value + 1);
        },
      ),
    [router],
  );

  useEffect(() => {
    const controller = new AbortController();
    currentAccount(controller.signal).then(
      (result) => {
        if (!controller.signal.aborted) {
          setAccount(result);
        }
      },
      (failure: unknown) => {
        if (controller.signal.aborted) {
          return;
        }
        if (failure instanceof ApiError && failure.status === 401) {
          const next = window.location.pathname + window.location.search;
          router.replace("/login?next=" + encodeURIComponent(next));
          return;
        }
        setError("暂时无法连接控制台，请重试。");
      },
    );
    return () => controller.abort();
  }, [attempt, router]);

  /** 只重试身份查询，不重放业务写请求。 */
  function retry() {
    setError("");
    setAttempt((value) => value + 1);
  }

  const wrongSection =
    account && account.role !== "platform_admin" && isAdminPath(pathname);
  useEffect(() => {
    if (wrongSection) {
      router.replace(consoleHome());
    }
  }, [wrongSection, router]);

  if (account && !wrongSection) {
    return (
      <AccountContext.Provider value={account}>
        {children}
      </AccountContext.Provider>
    );
  }
  return (
    <main className="session-status">
      <Brand />
      {error ? (
        <Feedback kind="error" action={<button onClick={retry}>重试</button>}>
          {error}
        </Feedback>
      ) : (
        <Feedback kind="loading">正在确认登录状态…</Feedback>
      )}
    </main>
  );
}
