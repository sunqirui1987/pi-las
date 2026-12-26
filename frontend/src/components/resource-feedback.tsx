import { Feedback } from "./feedback";

/** 统一呈现读取状态，错误时保留显式重试。 */
export function ResourceFeedback({
  loading,
  error,
  retry,
}: {
  loading?: boolean;
  error?: string;
  retry: () => void;
}) {
  if (loading) return <Feedback kind="loading">正在读取…</Feedback>;
  if (!error) return null;
  return (
    <Feedback
      kind="error"
      action={
        <button type="button" onClick={retry}>
          重试
        </button>
      }
    >
      {error}
    </Feedback>
  );
}
