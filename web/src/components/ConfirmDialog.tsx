import { useT } from "../i18n";
import { Button } from "./ds/Button";
import { Modal } from "./Modal";

interface ConfirmDialogProps {
  open: boolean;
  title: string;
  message: string;
  busy?: boolean;
  /** destructive confirmations state the effect AND get a danger button */
  danger?: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}

export function ConfirmDialog({ open, title, message, busy, danger = false, onConfirm, onCancel }: ConfirmDialogProps) {
  const t = useT();
  return (
    <Modal open={open} title={title} onClose={onCancel}>
      <p className="m-0">{message}</p>
      <footer className="xs-dialog__footer" style={{ paddingInline: 0, paddingBottom: 0 }}>
        <Button variant="ghost" onClick={onCancel}>
          {t("common.cancel")}
        </Button>
        <Button variant={danger ? "danger" : "primary"} onClick={onConfirm} disabled={busy}>
          {t("common.confirm")}
        </Button>
      </footer>
    </Modal>
  );
}
