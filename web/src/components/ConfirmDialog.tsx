import { useT } from "../i18n";
import { GhostButton, PrimaryButton } from "./fields";
import { Modal } from "./Modal";

interface ConfirmDialogProps {
  open: boolean;
  title: string;
  message: string;
  busy?: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}

export function ConfirmDialog({ open, title, message, busy, onConfirm, onCancel }: ConfirmDialogProps) {
  const t = useT();
  return (
    <Modal open={open} title={title} onClose={onCancel}>
      <p className="text-sm leading-7 text-ink-dim">{message}</p>
      <div className="flex justify-end gap-2">
        <GhostButton onClick={onCancel}>{t("common.cancel")}</GhostButton>
        <PrimaryButton onClick={onConfirm} disabled={busy}>
          {t("common.confirm")}
        </PrimaryButton>
      </div>
    </Modal>
  );
}
