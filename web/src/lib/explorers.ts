// Per-network block-explorer links for tx hashes. Extending for a new
// chain (BEP20 etc.) is one entry here — nothing else in the SPA knows
// about chains.
const explorers: Record<string, (tx: string) => string> = {
  TRC20: (tx) => `https://tronscan.org/#/transaction/${tx}`,
  BEP20: (tx) => `https://bscscan.com/tx/${tx}`,
};

// explorerTxUrl returns "" when the code has no mapping — callers
// render plain text instead of a dead link.
export function explorerTxUrl(networkCode: string, txHash: string): string {
  const f = explorers[networkCode];
  return f ? f(txHash) : "";
}
