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
import { Check, Copy } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { IconWeChat } from '@/assets/brand-icons'
import { Button } from '@/components/ui/button'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { useCopyToClipboard } from '@/hooks/use-copy-to-clipboard'
import { cn } from '@/lib/utils'

export const SUPPORT_WECHAT_ID = 'hkcustom0928'

type SupportWeChatBadgeProps = {
  className?: string
}

/** Displays the customer service WeChat ID with one-click copy in the app header. */
export function SupportWeChatBadge(props: SupportWeChatBadgeProps) {
  const { t } = useTranslation()
  const { copiedText, copyToClipboard } = useCopyToClipboard({ notify: true })
  const isCopied = copiedText === SUPPORT_WECHAT_ID
  const label = t('Customer Service WeChat: {{wechat}}', {
    wechat: SUPPORT_WECHAT_ID,
  })

  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            type='button'
            variant='outline'
            size='sm'
            onClick={() => void copyToClipboard(SUPPORT_WECHAT_ID)}
            aria-label={label}
            className={cn(
              'border-border/60 bg-muted/40 text-foreground/90 hover:bg-muted/80 h-7 gap-1.5 rounded-full px-2.5 text-xs font-medium',
              props.className
            )}
          >
            <IconWeChat
              aria-hidden='true'
              className='size-3.5 shrink-0 text-[#07C160]'
            />
            <span className='hidden whitespace-nowrap sm:inline'>{label}</span>
            {isCopied ? (
              <Check
                aria-hidden='true'
                className='text-success size-3 shrink-0'
              />
            ) : (
              <Copy
                aria-hidden='true'
                className='text-muted-foreground size-3 shrink-0'
              />
            )}
          </Button>
        }
      />
      <TooltipContent>
        <p>{isCopied ? t('Copied!') : t('Click to copy')}</p>
      </TooltipContent>
    </Tooltip>
  )
}
