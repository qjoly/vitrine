import { useEffect, useState, type ReactNode } from "react";
import { Modal } from "./Modal";

type Req = { title: ReactNode; message?: ReactNode; confirmLabel?: string; danger?: boolean; resolve: (ok: boolean) => void };
let push: ((r: Req) => void) | null = null;

export function confirm(opts: Omit<Req, "resolve">): Promise<boolean> {
  return new Promise((resolve) => {
    if (!push) return resolve(window.confirm(String(opts.title)));
    push({ ...opts, resolve });
  });
}

export function ConfirmHost() {
  const [req, setReq] = useState<Req | null>(null);
  useEffect(() => {
    push = setReq;
    return () => {
      push = null;
    };
  }, []);
  const done = (ok: boolean) => {
    req?.resolve(ok);
    setReq(null);
  };
  return (
    <Modal
      open={!!req}
      onClose={() => done(false)}
      title={req?.title}
      description={req?.message}
      footer={
        <>
          <button className="btn btn-secondary" onClick={() => done(false)}>
            Cancel
          </button>
          <button className={`btn ${req?.danger ? "btn-danger" : "btn-primary"}`} onClick={() => done(true)} autoFocus>
            {req?.confirmLabel ?? "Confirm"}
          </button>
        </>
      }
    >
      <div style={{ height: 8 }} />
    </Modal>
  );
}
