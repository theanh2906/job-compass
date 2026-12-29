package main

import (
	"context"

	"job-compass/internal/model"
	"job-compass/internal/store"
)

func defaultStarterSources() []model.ScraperSource {
	return []model.ScraperSource{
		{
			Name:         "Remotive — Remote Tech",
			Provider:     model.ProviderRemotive,
			BoardToken:   "software",
			Country:      "REMOTE",
			DefaultTrack: model.TrackFullstack,
			DefaultVisa:  "Remote Worldwide",
			Keywords:     []string{"engineer", "developer", "backend", "frontend", "fullstack", "ai"},
			Enabled:      true,
		},
		{
			Name:         "Halter (New Zealand)",
			Provider:     model.ProviderAshby,
			BoardToken:   "halter",
			Country:      "NZ",
			DefaultTrack: model.TrackFullstack,
			DefaultVisa:  "NZ Accredited Employer",
			Enabled:      true,
		},
		{
			Name:         "Canva (AU / Global)",
			Provider:     model.ProviderSmartRecruiters,
			BoardToken:   "Canva",
			Country:      "AU",
			DefaultTrack: model.TrackFullstack,
			DefaultVisa:  "Visa Sponsorship Available",
			Enabled:      true,
		},
		{
			Name:         "Wise (SG / EU / Global)",
			Provider:     model.ProviderSmartRecruiters,
			BoardToken:   "Wise",
			Country:      "SG",
			DefaultTrack: model.TrackBackend,
			DefaultVisa:  "Relocation / Visa Support",
			Enabled:      true,
		},
		{
			Name:         "Linear (Remote)",
			Provider:     model.ProviderAshby,
			BoardToken:   "linear",
			Country:      "REMOTE",
			DefaultTrack: model.TrackFullstack,
			DefaultVisa:  "Remote Worldwide",
			Enabled:      true,
		},
		{
			Name:         "Supabase (Remote)",
			Provider:     model.ProviderAshby,
			BoardToken:   "supabase",
			Country:      "REMOTE",
			DefaultTrack: model.TrackBackend,
			DefaultVisa:  "Remote Worldwide",
			Enabled:      true,
		},
		{
			Name:         "PostHog (Remote)",
			Provider:     model.ProviderAshby,
			BoardToken:   "posthog",
			Country:      "REMOTE",
			DefaultTrack: model.TrackFullstack,
			DefaultVisa:  "Remote Worldwide",
			Enabled:      true,
		},
		{
			Name:         "Vercel (Global / Remote)",
			Provider:     model.ProviderGreenhouse,
			BoardToken:   "vercel",
			Country:      "REMOTE",
			DefaultTrack: model.TrackFullstack,
			DefaultVisa:  "Remote / Visa Support",
			Enabled:      true,
		},
		{
			Name:         "ElevenLabs (AI / Remote)",
			Provider:     model.ProviderAshby,
			BoardToken:   "elevenlabs",
			Country:      "REMOTE",
			DefaultTrack: model.TrackAI,
			DefaultVisa:  "Remote / Relocation",
			Enabled:      true,
		},
		{
			Name:         "Culture Amp (Australia)",
			Provider:     model.ProviderGreenhouse,
			BoardToken:   "cultureamp",
			Country:      "AU",
			DefaultTrack: model.TrackFullstack,
			DefaultVisa:  "Visa Sponsorship Available",
			Enabled:      true,
		},
	}
}

func defaultStarterKits() []model.ApplicationAsset {
	return []model.ApplicationAsset{
		{
			Kind:     model.KitKindCoverLetter,
			Market:   "GLOBAL",
			Track:    "general",
			Title:    "Cover Letter Mẫu — Global / Remote",
			Subtitle: "Dùng chung cho các vị trí Engineering, Product & Tech",
			Tags:     []string{"remote", "global", "starter"},
			IsPinned: true,
			Content: `Dear [Hiring Manager],

I am excited to apply for the [Role Title] role at [Company Name] ([Location]). Your team's focus on building reliable, user-centered products strongly aligns with my background and the way I like to work.

In recent roles, I have delivered end-to-end projects from scoping through launch, collaborated across distributed time zones, and prioritized measurable outcomes over busywork.

I am available to start with a notice period of [Notice Period] and would welcome the chance to discuss how I can contribute to [Company Name].

Best regards,
[Your Name]`,
		},
		{
			Kind:     model.KitKindCV,
			Market:   "GLOBAL",
			Track:    "general",
			Title:    "Tóm tắt CV / Executive Summary",
			Subtitle: "Đoạn mở đầu ngắn gọn để tùy biến nhanh theo từng vị trí",
			Tags:     []string{"cv", "summary", "starter"},
			IsPinned: false,
			Content: `Summary for [Role Title] at [Company Name]

• Results-focused professional with experience delivering high-impact initiatives in [Location] and remote-first teams.
• Comfortable owning projects end-to-end, communicating clearly with stakeholders, and iterating quickly on feedback.
• Notice period: [Notice Period] | Target compensation: [Salary Expectation].`,
		},
		{
			Kind:     model.KitKindScreeningQA,
			Market:   "GLOBAL",
			Track:    "general",
			Title:    "Trả lời nhanh: Notice Period & Relocation",
			Subtitle: "Mẫu câu trả lời form ứng tuyển (Screening Question)",
			Tags:     []string{"screening", "availability", "starter"},
			IsPinned: false,
			Content: `I am currently available with a notice period of [Notice Period]. For the [Role Title] position at [Company Name] ([Location]), I am comfortable working in a distributed/remote setup and happy to discuss relocation or visa sponsorship details during our first conversation. Expected compensation: [Salary Expectation].`,
		},
	}
}

func bootstrapStarterData(ctx context.Context, st *store.Store) (seededSources int, seededKits int, err error) {
	existingSources, err := st.ListSources(ctx)
	if err != nil {
		return 0, 0, err
	}
	if len(existingSources) == 0 {
		for _, src := range defaultStarterSources() {
			if _, err := st.CreateSource(ctx, src); err != nil {
				return seededSources, seededKits, err
			}
			seededSources++
		}
	}

	existingKits, err := st.ListKits(ctx, "", "", "")
	if err != nil {
		return seededSources, seededKits, err
	}
	if len(existingKits) == 0 {
		for _, kit := range defaultStarterKits() {
			if _, err := st.CreateKit(ctx, kit); err != nil {
				return seededSources, seededKits, err
			}
			seededKits++
		}
	}

	return seededSources, seededKits, nil
}
