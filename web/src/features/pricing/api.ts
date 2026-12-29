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
import { api } from '@/lib/api'

import type {
  PricingData,
  SeedanceAvailabilityResponse,
  YuanliuAvailabilityResponse,
} from './types'

// ----------------------------------------------------------------------------
// Pricing APIs
// ----------------------------------------------------------------------------

// Get model pricing data
export async function getPricing(): Promise<PricingData> {
  const res = await api.get('/api/pricing')
  return res.data
}

/** 查询当前用户可见的源流模型供给状态；结果可能来自网关短期缓存。 */
export async function getYuanliuAvailability(): Promise<YuanliuAvailabilityResponse> {
  const res = await api.get('/api/pricing/yuanliu-availability')
  return res.data
}

/** 查询当前用户可见的 Seedance Unified Video 模型目录状态。 */
export async function getSeedanceAvailability(): Promise<SeedanceAvailabilityResponse> {
  const res = await api.get('/api/pricing/seedance-availability')
  return res.data
}

/** 管理员设置模型广场优先推荐置顶状态。 */
export async function updateRecommendedModel(
  modelName: string,
  recommended: boolean
): Promise<{
  success: boolean
  message?: string
  data?: { recommended_models: string[] }
}> {
  const res = await api.put('/api/pricing/recommended', {
    model_name: modelName,
    recommended,
  })
  return res.data
}

/** 管理员设置模型广场维护状态并隔绝请求。 */
export async function updateMaintenanceModel(
  modelName: string,
  maintenance: boolean
): Promise<{
  success: boolean
  message?: string
  data?: { maintenance_models: string[] }
}> {
  const res = await api.put('/api/pricing/maintenance', {
    model_name: modelName,
    maintenance,
  })
  return res.data
}
