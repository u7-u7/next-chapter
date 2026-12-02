import type { RouteRecordRaw } from 'vue-router'
import { careerPages } from '../views/career/catalog'

export const careerRoutes: RouteRecordRaw[] = [{
  path: '/career', name: 'career', redirect: '/career/dashboard',
  component: () => import('../views/career/CareerLayout.vue'),
  meta: { requiresAuth: true, requiresInit: true },
  children: careerPages.map(page => ({
    path: page.id, name: `career-${page.id}`,
    component: page.id === 'dashboard'
      ? () => import('../views/career/CareerDashboard.vue')
      : page.id === 'profile'
        ? () => import('../views/career/CareerProfile.vue')
        : ['resumes', 'jobs'].includes(page.id)
          ? () => import('../views/career/CareerDocuments.vue')
          : page.id === 'resume-analysis'
            ? () => import('../views/career/CareerResumeAnalysis.vue')
            : page.id === 'match'
              ? () => import('../views/career/CareerMatch.vue')
              : page.id === 'resume-editor'
                ? () => import('../views/career/CareerComposition.vue')
                : page.id === 'applications'
                  ? () => import('../views/career/CareerApplications.vue')
                  : page.id === 'interview'
                    ? () => import('../views/career/CareerInterview.vue')
                    : page.id === 'roadmap'
                      ? () => import('../views/career/CareerRoadmap.vue')
                      : page.id === 'progress'
                        ? () => import('../views/career/CareerProgress.vue')
                        : page.id === 'knowledge'
                          ? () => import('../views/career/CareerKnowledge.vue')
                        : page.id === 'memory'
                          ? () => import('../views/career/CareerMemory.vue')
                          : page.id === 'evaluation'
                            ? () => import('../views/career/CareerEvaluation.vue')
                            : page.id === 'settings'
                              ? () => import('../views/career/CareerSettings.vue')
                              : () => import('../views/career/CareerPlanned.vue'),
    meta: { requiresAuth: true, requiresInit: true, careerId: page.id },
  })),
}]
