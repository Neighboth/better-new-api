/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import {
  Check,
  Clock,
  Coins,
  Copy,
  ExternalLink,
  History,
  Info,
  Loader2,
  Send,
  XCircle,
} from 'lucide-react'
import { useState, useEffect, useCallback, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { PaymentOrderStatus } from '@/features/payments/components/payment-order-status'
import type { PaymentOrder } from '@/features/payments/types'
import { formatQuota } from '@/lib/format'

import {
  createCryptoDeposit,
  submitCryptoTxHash,
  getUserCryptoDeposits,
  type CryptoDepositItem,
} from '../../api'
import type { TopupInfo } from '../../types'

const emptyCryptoWallets: NonNullable<TopupInfo['crypto_wallets']> = []

interface ManualCryptoPaymentDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  topupInfo: TopupInfo | null
  topupAmount: number
  onSuccess?: () => void
  donation?: {
    modelId: number
    noticeDescription: string
    submittedMessage: string
  }
}

interface VerifiedCryptoPaymentDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  verifiedOrder: PaymentOrder
  onSuccess?: () => void
  onStartNew?: () => void
}

// Secure provider orders share the site's crypto modal, never its manual
// deposit/TxID approval endpoints or wallet-credit success wording.
export function CryptoPaymentDialog(
  props: ManualCryptoPaymentDialogProps | VerifiedCryptoPaymentDialogProps
) {
  const { t } = useTranslation()
  if ('verifiedOrder' in props) {
    return (
      <Dialog open={props.open} onOpenChange={props.onOpenChange}>
        <DialogContent className='max-h-[90dvh] overflow-y-auto sm:max-w-lg'>
          <DialogHeader>
            <DialogTitle>
              {props.verifiedOrder.purpose === 'model_donation'
                ? t('Donate to this model')
                : t('Crypto Currency Topup')}
            </DialogTitle>
            <DialogDescription>
              {t(
                'Only a verified provider callback can confirm payment. Returning from checkout is not payment confirmation.'
              )}
            </DialogDescription>
          </DialogHeader>
          <PaymentOrderStatus
            key={props.verifiedOrder.id}
            order={props.verifiedOrder}
            active={props.open}
            onSuccess={props.onSuccess}
            onStartNew={props.onStartNew}
          />
        </DialogContent>
      </Dialog>
    )
  }
  return <ManualCryptoPaymentDialog {...props} />
}

function ManualCryptoPaymentDialog({
  open,
  onOpenChange,
  topupInfo,
  topupAmount,
  onSuccess,
  donation,
}: ManualCryptoPaymentDialogProps) {
  const { t } = useTranslation()
  const wallets = topupInfo?.crypto_wallets || emptyCryptoWallets

  const [selectedWalletId, setSelectedWalletId] = useState<string>('')
  const pendingDonation = useRef<{ key: string; id: string } | null>(null)
  const [txHash, setTxHash] = useState('')
  const [senderAddress, setSenderAddress] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [copiedAddress, setCopiedAddress] = useState(false)
  const [copiedRef, setCopiedRef] = useState(false)
  const [submittedDeposit, setSubmittedDeposit] = useState<{
    id: number
    reference_code: string
    network: string
    amount: number
  } | null>(null)

  const [activeTab, setActiveTab] = useState<'pay' | 'history'>('pay')
  const [historyList, setHistoryList] = useState<CryptoDepositItem[]>([])
  const [historyLoading, setHistoryLoading] = useState(false)
  const donationPurpose = donation ? 'model_donation' : undefined

  // Cleanup state when dialog closes
  useEffect(() => {
    if (!open) {
      setTxHash('')
      setSenderAddress('')
      setSubmitting(false)
      setSubmittedDeposit(null)
      setCopiedAddress(false)
      setCopiedRef(false)
      setActiveTab('pay')
    }
  }, [open])

  useEffect(() => {
    if (
      wallets.length > 0 &&
      !wallets.some((wallet) => wallet.id === selectedWalletId)
    ) {
      setSelectedWalletId(wallets[0].id)
    }
  }, [wallets, selectedWalletId])

  const selectedWallet =
    wallets.find((w) => w.id === selectedWalletId) || wallets[0]

  const fetchHistory = useCallback(async () => {
    try {
      setHistoryLoading(true)
      setHistoryList([])
      const res = await getUserCryptoDeposits(0, 20, donationPurpose)
      if (res?.success && res.data?.items) {
        setHistoryList(res.data.items)
      }
    } catch {
      // ignore
    } finally {
      setHistoryLoading(false)
    }
  }, [donationPurpose])

  useEffect(() => {
    if (open && activeTab === 'history') {
      fetchHistory()
    }
  }, [open, activeTab, fetchHistory])

  const handleCopy = (text: string, type: 'address' | 'ref') => {
    navigator.clipboard.writeText(text)
    if (type === 'address') {
      setCopiedAddress(true)
      setTimeout(() => setCopiedAddress(false), 2000)
    } else {
      setCopiedRef(true)
      setTimeout(() => setCopiedRef(false), 2000)
    }
    toast.success(t('Copied to clipboard'))
  }

  const handleSubmit = async () => {
    if (submitting) return
    if (!selectedWallet) {
      toast.error(t('Please select a crypto network'))
      return
    }
    const cleanTx = txHash.trim()
    if (!cleanTx) {
      toast.error(
        t('Please enter the Transaction Hash (TxID) of your transfer')
      )
      return
    }

    try {
      setSubmitting(true)
      if (donation) {
        const key = JSON.stringify([
          donation.modelId,
          selectedWallet.id,
          selectedWallet.network,
          topupAmount.toFixed(2),
        ])
        if (pendingDonation.current?.key !== key) {
          pendingDonation.current = { key, id: crypto.randomUUID() }
        }
      }

      // Step 1: Create deposit record
      const createRes = await createCryptoDeposit({
        amount: topupAmount,
        amount_usd: donation ? topupAmount.toFixed(2) : undefined,
        network: selectedWallet.network,
        wallet_id: selectedWallet.id,
        purpose: donation ? 'model_donation' : undefined,
        model_id: donation?.modelId,
        request_id: donation ? pendingDonation.current?.id : undefined,
      })

      if (!createRes?.success || !createRes.data?.id) {
        toast.error(
          createRes?.message || t('Failed to create payment deposit record')
        )
        return
      }

      const depositId = createRes.data.id
      const refCode = createRes.data.reference_code

      // Step 2: Submit TxHash
      const submitRes = await submitCryptoTxHash({
        purpose: donation ? 'model_donation' : undefined,
        id: depositId,
        tx_hash: cleanTx,
        sender_address: senderAddress.trim(),
      })

      if (!submitRes?.success) {
        toast.error(submitRes?.message || t('Failed to submit TxID'))
        return
      }

      pendingDonation.current = null
      setSubmittedDeposit({
        id: depositId,
        reference_code: refCode,
        network: selectedWallet.network,
        amount: topupAmount,
      })
      setTxHash('')
      setSenderAddress('')
      toast.success(
        donation?.submittedMessage ||
          t('Crypto payment notice submitted successfully!')
      )
      if (!donation) onSuccess?.()
    } catch (err: unknown) {
      const msg =
        err instanceof Error
          ? err.message
          : t('An error occurred during the transaction')
      toast.error(msg)
    } finally {
      setSubmitting(false)
    }
  }

  const getExplorerUrl = (network: string, hash: string) => {
    const n = network.toLowerCase()
    const cleanHash = hash.trim()
    if (n.includes('trc') || n.includes('tron')) {
      return `https://tronscan.org/#/transaction/${cleanHash}`
    }
    if (n.includes('bep') || n.includes('bsc') || n.includes('binance')) {
      return `https://bscscan.com/tx/${cleanHash}`
    }
    if (n.includes('erc') || n.includes('eth') || n.includes('ethereum')) {
      return `https://etherscan.io/tx/${cleanHash}`
    }
    if (n.includes('sol')) {
      return `https://solscan.io/tx/${cleanHash}`
    }
    if (n.includes('btc') || n.includes('bitcoin')) {
      return `https://mempool.space/tx/${cleanHash}`
    }
    return ''
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className='max-h-[90vh] max-w-xl overflow-y-auto sm:max-w-2xl'>
        <DialogHeader>
          <div className='flex items-center gap-2'>
            <div className='bg-primary/10 text-primary rounded-lg p-2'>
              <Coins className='h-5 w-5' />
            </div>
            <div>
              <DialogTitle>
                {donation
                  ? t('Donate to this model')
                  : t('Crypto Currency Topup')}
              </DialogTitle>
              <DialogDescription>
                {donation?.noticeDescription ||
                  t(
                    'Select the network, send the transfer, and submit your TxID.'
                  )}
              </DialogDescription>
            </div>
          </div>
        </DialogHeader>

        <Tabs
          value={activeTab}
          onValueChange={(val) => setActiveTab(val as 'pay' | 'history')}
          className='mt-2 w-full'
        >
          <TabsList className='grid w-full grid-cols-2'>
            <TabsTrigger value='pay' className='gap-2'>
              <Send className='h-4 w-4' />
              {t('Payment Notice')}
            </TabsTrigger>
            <TabsTrigger value='history' className='gap-2'>
              <History className='h-4 w-4' />
              {t('My Payment History')}
            </TabsTrigger>
          </TabsList>

          <TabsContent value='pay' className='space-y-4 pt-3'>
            {submittedDeposit && (
              <div className='bg-card animate-in fade-in space-y-4 rounded-lg border p-6 text-center'>
                <div className='mx-auto flex h-12 w-12 items-center justify-center rounded-full bg-emerald-500/10 text-emerald-500'>
                  <Check className='h-6 w-6' />
                </div>
                <div>
                  <h3 className='text-foreground text-base font-semibold'>
                    {t('Payment Notice Received!')}
                  </h3>
                  <p className='text-muted-foreground mt-1 text-xs'>
                    {donation?.submittedMessage ||
                      t(
                        'Your transfer will be credited to your account after verification on the blockchain and administrator approval.'
                      )}
                  </p>
                </div>

                <div className='bg-muted/50 mx-auto max-w-sm space-y-2 rounded-lg p-4 text-left'>
                  <div className='flex items-center justify-between text-xs'>
                    <span className='text-muted-foreground'>
                      {t('Reference Code')}:
                    </span>
                    <div className='flex items-center gap-1.5'>
                      <span className='text-foreground font-mono text-sm font-bold'>
                        {submittedDeposit.reference_code}
                      </span>
                      <Button
                        type='button'
                        variant='ghost'
                        size='icon'
                        className='h-6 w-6'
                        onClick={() =>
                          handleCopy(submittedDeposit.reference_code, 'ref')
                        }
                      >
                        {copiedRef ? (
                          <Check className='h-3 w-3 text-emerald-500' />
                        ) : (
                          <Copy className='h-3 w-3' />
                        )}
                      </Button>
                    </div>
                  </div>
                  <div className='flex justify-between text-xs'>
                    <span className='text-muted-foreground'>
                      {t('Network')}:
                    </span>
                    <span className='text-foreground font-medium'>
                      {submittedDeposit.network}
                    </span>
                  </div>
                  <div className='flex justify-between text-xs'>
                    <span className='text-muted-foreground'>
                      {t('Amount')}:
                    </span>
                    <span className='font-semibold text-emerald-600 dark:text-emerald-400'>
                      ${submittedDeposit.amount}
                    </span>
                  </div>
                </div>

                <div className='flex justify-center gap-3 pt-2'>
                  <Button
                    type='button'
                    variant='outline'
                    onClick={() => {
                      setSubmittedDeposit(null)
                      setActiveTab('history')
                    }}
                  >
                    {t('View History')}
                  </Button>
                  <Button
                    type='button'
                    onClick={() => setSubmittedDeposit(null)}
                  >
                    {t('Submit New Notice')}
                  </Button>
                </div>
              </div>
            )}
            {!submittedDeposit && wallets.length === 0 && (
              <Alert>
                <Info className='h-4 w-4' />
                <AlertDescription>
                  {t(
                    'No cryptocurrency wallets are configured. Please contact the administrator.'
                  )}
                </AlertDescription>
              </Alert>
            )}
            {!submittedDeposit && wallets.length > 0 && (
              <>
                {/* Network Selection */}
                <div className='space-y-2'>
                  <Label className='text-xs font-medium'>
                    {t('1. Select Crypto Network')}
                  </Label>
                  <div className='grid grid-cols-2 gap-2 sm:grid-cols-3'>
                    {wallets.map((w) => (
                      <Button
                        key={w.id}
                        type='button'
                        variant={
                          selectedWalletId === w.id ? 'default' : 'outline'
                        }
                        aria-pressed={selectedWalletId === w.id}
                        disabled={submitting}
                        className='flex h-auto flex-col items-start justify-start gap-0.5 px-3 py-2 text-left'
                        onClick={() => setSelectedWalletId(w.id)}
                      >
                        <span className='max-w-full truncate text-xs font-semibold'>
                          {w.network}
                        </span>
                        {w.min_deposit ? (
                          <span className='text-[10px] opacity-70'>
                            {t('Minimum:')} ${w.min_deposit}
                          </span>
                        ) : null}
                      </Button>
                    ))}
                  </div>
                </div>

                {/* Target Address & QR Box */}
                {selectedWallet && (
                  <div className='bg-muted/20 space-y-3 rounded-lg border p-4'>
                    <div className='flex items-center justify-between'>
                      <span className='text-muted-foreground text-xs font-semibold tracking-wider uppercase'>
                        {t('Transfer Address')} ({selectedWallet.network})
                      </span>
                      <Badge
                        variant='outline'
                        className='font-mono text-[11px]'
                      >
                        {donation ? t('Amount') : t('To Deposit')}: $
                        {topupAmount}
                      </Badge>
                    </div>

                    <div className='bg-background flex items-center gap-2 rounded-md border p-2'>
                      <code className='flex-1 font-mono text-xs break-all select-all'>
                        {selectedWallet.address}
                      </code>
                      <Button
                        type='button'
                        variant='secondary'
                        size='sm'
                        className='h-7 gap-1 px-2.5 text-xs'
                        onClick={() =>
                          handleCopy(selectedWallet.address, 'address')
                        }
                      >
                        {copiedAddress ? (
                          <>
                            <Check className='h-3.5 w-3.5 text-emerald-500' />
                            {t('Copied')}
                          </>
                        ) : (
                          <>
                            <Copy className='h-3.5 w-3.5' />
                            {t('Copy')}
                          </>
                        )}
                      </Button>
                    </div>

                    {selectedWallet.qr_code && (
                      <div className='flex justify-center pt-1'>
                        <img
                          src={selectedWallet.qr_code}
                          alt='QR Code'
                          className='h-28 w-28 rounded border bg-white object-contain p-1'
                        />
                      </div>
                    )}

                    {topupInfo?.crypto_instructions && (
                      <p className='text-muted-foreground text-xs leading-relaxed whitespace-pre-wrap'>
                        {topupInfo.crypto_instructions}
                      </p>
                    )}
                  </div>
                )}

                {/* TxID & Sender Address Inputs */}
                <div className='space-y-3 pt-1'>
                  <div className='space-y-1.5'>
                    <div className='flex items-center justify-between'>
                      <Label
                        htmlFor='crypto-tx-hash'
                        className='text-xs font-medium'
                      >
                        {t('2. Transaction Hash (TxID)')}{' '}
                        <span className='text-destructive'>*</span>
                      </Label>
                      <span className='text-muted-foreground text-[11px]'>
                        {t('Required to verify your payment')}
                      </span>
                    </div>
                    <Input
                      id='crypto-tx-hash'
                      placeholder={t('Example: 0x8a92... or b41c...')}
                      value={txHash}
                      onChange={(e) => setTxHash(e.target.value)}
                      className='font-mono text-xs'
                    />
                  </div>

                  <div className='space-y-1.5'>
                    <Label
                      htmlFor='crypto-sender-address'
                      className='text-xs font-medium'
                    >
                      {t('Sender Wallet Address (Optional)')}
                    </Label>
                    <Input
                      id='crypto-sender-address'
                      placeholder={t('Wallet address you sent from')}
                      value={senderAddress}
                      onChange={(e) => setSenderAddress(e.target.value)}
                      className='font-mono text-xs'
                    />
                  </div>
                </div>

                <div className='flex justify-end gap-2 border-t pt-3'>
                  <Button
                    type='button'
                    variant='outline'
                    onClick={() => onOpenChange(false)}
                    disabled={submitting}
                  >
                    {t('Close')}
                  </Button>
                  <Button
                    type='button'
                    onClick={handleSubmit}
                    disabled={submitting || !txHash.trim()}
                    className='gap-2'
                  >
                    {submitting ? (
                      <>
                        <Loader2 className='h-4 w-4 animate-spin' />
                        {t('Submitting...')}
                      </>
                    ) : (
                      <>
                        <Send className='h-4 w-4' />
                        {t('Submit Payment')}
                      </>
                    )}
                  </Button>
                </div>
              </>
            )}
          </TabsContent>

          <TabsContent value='history' className='space-y-3 pt-3'>
            {historyLoading && (
              <div className='text-muted-foreground flex items-center justify-center gap-2 py-8 text-center text-xs'>
                <Loader2 className='h-4 w-4 animate-spin' />
                {t('Loading crypto payments...')}
              </div>
            )}
            {!historyLoading && historyList.length === 0 && (
              <div className='text-muted-foreground rounded-lg border border-dashed p-8 text-center text-xs'>
                {t('You have not submitted any crypto payment notices yet.')}
              </div>
            )}
            {!historyLoading && historyList.length > 0 && (
              <div className='max-h-[50vh] space-y-2.5 overflow-y-auto pr-1'>
                {historyList.map((item) => {
                  const explorerUrl = getExplorerUrl(item.network, item.tx_hash)
                  return (
                    <div
                      key={item.id}
                      className='bg-card space-y-2 rounded-lg border p-3.5 text-xs'
                    >
                      <div className='flex items-center justify-between'>
                        <div className='flex items-center gap-2'>
                          <Badge
                            variant='outline'
                            className='font-mono text-[11px] font-bold'
                          >
                            {item.reference_code}
                          </Badge>
                          <span className='text-foreground font-semibold'>
                            {item.network}
                          </span>
                        </div>
                        <div className='flex items-center gap-2'>
                          <span className='font-bold text-emerald-600 dark:text-emerald-400'>
                            ${item.amount}
                          </span>
                          {item.status === 'pending' && (
                            <Badge
                              variant='secondary'
                              className='bg-primary/10 text-primary gap-1'
                            >
                              <Clock className='h-3 w-3' />
                              {t('Pending')}
                            </Badge>
                          )}
                          {item.status === 'approved' && (
                            <Badge
                              variant='secondary'
                              className='gap-1 bg-emerald-500/10 text-emerald-600 dark:text-emerald-400'
                            >
                              <Check className='h-3 w-3' />
                              {t('Approved')}
                            </Badge>
                          )}
                          {item.status === 'rejected' && (
                            <Badge variant='destructive' className='gap-1'>
                              <XCircle className='h-3 w-3' />
                              {t('Rejected')}
                            </Badge>
                          )}
                        </div>
                      </div>

                      <div className='text-muted-foreground flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px]'>
                        <span>
                          {t('Date')}:{' '}
                          {new Date(item.create_time * 1000).toLocaleString()}
                        </span>
                        {!donation && item.quota > 0 && (
                          <span>
                            {t('Credited Quota')}: {formatQuota(item.quota)}
                          </span>
                        )}
                      </div>

                      {item.tx_hash && (
                        <div className='flex items-center gap-1.5 border-t pt-1 text-[11px]'>
                          <span className='text-muted-foreground'>TxID:</span>
                          <span className='max-w-[280px] truncate font-mono select-all'>
                            {item.tx_hash}
                          </span>
                          {explorerUrl && (
                            <a
                              href={explorerUrl}
                              target='_blank'
                              rel='noreferrer'
                              className='text-primary ml-auto inline-flex items-center gap-0.5 hover:underline'
                            >
                              {t('Explorer')}
                              <ExternalLink className='h-3 w-3' />
                            </a>
                          )}
                        </div>
                      )}

                      {item.status === 'rejected' && item.reject_reason && (
                        <div className='text-destructive bg-destructive/10 rounded p-2 text-[11px]'>
                          {t('Rejection Reason')}: {item.reject_reason}
                        </div>
                      )}
                    </div>
                  )
                })}
              </div>
            )}
          </TabsContent>
        </Tabs>
      </DialogContent>
    </Dialog>
  )
}
