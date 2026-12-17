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

import { Badge } from '@/components/ui/badge'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'

import type { ParamRow } from '../lib/examples'

export type ParamTableProps = {
  rows: ParamRow[]
}

export function ParamTable(props: ParamTableProps) {
  const { t } = useTranslation()

  return (
    <div className='border-border/60 overflow-x-auto rounded-lg border'>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead className='w-48'>{t('Parameter')}</TableHead>
            <TableHead className='w-32'>{t('Type')}</TableHead>
            <TableHead className='w-24'>{t('Required')}</TableHead>
            <TableHead>{t('Description')}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {props.rows.map((row) => (
            <TableRow key={row.name}>
              <TableCell className='font-mono text-xs font-medium'>
                {row.name}
              </TableCell>
              <TableCell className='text-muted-foreground font-mono text-xs'>
                {row.type}
              </TableCell>
              <TableCell>
                {row.required ? (
                  <Badge variant='default' className='text-xs'>
                    {t('Required')}
                  </Badge>
                ) : (
                  <Badge variant='outline' className='text-xs'>
                    {t('Optional')}
                  </Badge>
                )}
              </TableCell>
              <TableCell className='text-muted-foreground text-sm whitespace-normal'>
                {t(row.descriptionKey)}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  )
}
