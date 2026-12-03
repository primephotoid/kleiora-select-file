'use client';

import { useEffect, useState } from 'react';
import { PricelistGallery } from '@/components/PricelistGallery';
import { RegionSwitcher } from '@/components/RegionSwitcher';
import { PackageItem, PromoSettings, apiRequest } from '@/lib/api';
import { useRegion } from '@/lib/useRegion';

interface Props {
  packages: PackageItem[];
  subtitle?: string;
  title?: string;
}

export function HomePricelist({ packages, subtitle, title }: Props) {
  const { region, setRegion, detecting } = useRegion();
  const [promoSettings, setPromoSettings] = useState<PromoSettings | null>(null);

  useEffect(() => {
    apiRequest<PromoSettings>('/promo-settings')
      .then(setPromoSettings)
      .catch(() => setPromoSettings(null));
  }, []);

  return (
    <div>
      <RegionSwitcher region={region} detecting={detecting} onSwitch={setRegion} />
      <PricelistGallery
        packages={packages}
        subtitle={subtitle}
        title={title}
        region={region}
        promoSettings={promoSettings}
      />
    </div>
  );
}
