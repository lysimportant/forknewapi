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
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'

export type CodeExampleCardProps = {
  title: string
  method?: string
  endpoint?: string
  code: string
}

export function CodeExampleCard(props: CodeExampleCardProps) {
  const { t } = useTranslation()

  return (
    <Card>
      <CardHeader className='flex flex-row items-center justify-between gap-3 space-y-0 pb-3'>
        <div className='flex min-w-0 flex-wrap items-center gap-2'>
          <CardTitle className='text-sm font-semibold'>{props.title}</CardTitle>
          {props.method ? (
            <Badge variant='secondary' className='font-mono text-xs'>
              {props.method}
            </Badge>
          ) : null}
          {props.endpoint ? (
            <code className='bg-muted text-muted-foreground rounded px-1.5 py-0.5 font-mono text-xs'>
              {props.endpoint}
            </code>
          ) : null}
        </div>
        <CopyButton
          value={props.code}
          variant='outline'
          size='sm'
          className='h-7 gap-1.5 px-2.5 text-xs'
          iconClassName='size-3.5'
        >
          <span>{t('Copy')}</span>
        </CopyButton>
      </CardHeader>
      <CardContent>
        <pre className='bg-muted/60 border-border/60 overflow-x-auto rounded-lg border p-3.5 font-mono text-xs leading-relaxed'>
          <code>{props.code}</code>
        </pre>
      </CardContent>
    </Card>
  )
}
